package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

type deletingCluster struct {
	*changingCluster
	gone bool
	old  bool // from before the condition
	// change runs as DeleteBox arrives.
	change func(*deletingCluster)
}

func (c *deletingCluster) GetBox(ctx context.Context, name string) (*sdk.Box, error) {
	var gone bool
	c.set(func() { gone = c.gone })
	if gone {
		return nil, &sdk.APIError{Status: 404, Code: "not_found"}
	}
	return c.changingCluster.GetBox(ctx, name)
}

func (c *deletingCluster) DeleteBox(_ context.Context, box string, o sdk.ActionOptions) (res *sdk.Result, err error) {
	c.set(func() {
		c.calls = append(c.calls, fmt.Sprintf("%s %d", box, o.IfRevision))
		if c.change != nil {
			c.change(c)
		}
		switch err = c.scaleErr; {
		case err != nil:
		case o.IfRevision == 0:
			err = errors.New("a delete without the condition")
		case c.old:
			err = fmt.Errorf("%w: upgrade it", sdk.ErrIncompatible)
		case o.IfRevision < 0:
			err = &sdk.APIError{Status: 400, Code: "invalid", Message: "ifRevision must be a Box revision number"}
		case c.gone:
			err = &sdk.APIError{Status: 404, Code: "not_found"}
		case o.IfRevision != c.revision:
			err = &sdk.APIError{Status: 412, Code: "conflict", Message: "stale revision"}
		default:
			c.gone = true
			res = &sdk.Result{OperationID: "op-d", Box: box, Phase: sdk.PhaseRunning}
			c.operations["op-d"] = res
		}
	})
	return res, err
}

const deleteShop = "/api/boxes/shop/delete"

func deletion(name string, revision int64) string {
	return asJSON(DeleteBoxRequest{name, password, revision})
}

// deleteLog is what the activity log says about deleted Boxes, oldest first.
func deleteLog(t *testing.T, p *portal) []string {
	t.Helper()
	entries, err := p.cfg.Log.List(t.Context(), 100, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range slices.Backward(entries) {
		if s := fmt.Sprint(e); strings.Contains(s, hidden) || strings.Contains(s, password) {
			t.Errorf("the log has too much: %+v", e)
		}
		if e.Action == "delete box" {
			out = append(out, e.User+" "+e.Target+" "+e.Result)
		}
	}
	return out
}

func TestDeleteBox(t *testing.T) {
	t.Parallel()
	for phase, result := range map[string]string{sdk.PhaseSucceeded: "succeeded", sdk.PhaseFailed: "failed"} {
		cluster := &deletingCluster{changingCluster: newChanging()}
		p := newPortal(t, cluster)
		go Follow(t.Context(), cluster, p.cfg.Log, 5*time.Millisecond)
		c := p.signIn("admin")
		if got := strings.TrimSpace(p.want(c, "POST", deleteShop, deletion("shop", 4), 202)); got != `{"operation":"op-d"}` {
			t.Error(got)
		}
		if want := []string{"shop 4"}; !slices.Equal(cluster.calls, want) {
			t.Errorf("the master got %q", cluster.calls)
		}
		// The Box is gone, and its operation can still be followed.
		p.want(c, "GET", "/api/boxes/shop/operations/op-d", "", 200)
		p.want(c, "POST", deleteShop, deletion("shop", 4), 404)
		cluster.set(func() { cluster.operations["op-d"].Phase = phase })
		want := []string{"admin shop started: revision 4", "admin shop " + result + ": revision 4"}
		for range 200 {
			if slices.Equal(deleteLog(t, p), want) {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		wantLog(t, deleteLog(t, p), want...)
	}
}

func TestDeleteBoxRefused(t *testing.T) {
	t.Parallel()
	cluster := &deletingCluster{changingCluster: newChanging()}
	p := newPortal(t, cluster)
	for _, who := range []string{"viewer", "operator", "shop-operator", "new-admin"} {
		p.want(p.signIn(who), "POST", deleteShop, deletion("shop", 4), 403)
	}
	p.want(p.browser(), "POST", deleteShop, deletion("shop", 4), 401)
	c := p.signIn("admin")
	if res, _ := p.do(c, "POST", deleteShop, deletion("shop", 4), "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"); res.StatusCode != 403 {
		t.Errorf("from another website: %d", res.StatusCode)
	}
	for _, x := range []struct {
		box, body string
		status    int
		code      string
	}{
		{"ghost", deletion("ghost", 4), 404, "not_found"}, {"shop", ``, 400, "invalid"}, {"shop", deletion("shop", 0), 400, "invalid"},
		{"shop", deletion("", 4), 400, "wrong_name"}, {"shop", deletion("billing", 4), 400, "wrong_name"}, {"shop", deletion("Shop", 4), 400, "wrong_name"}, {"shop", deletion("shop ", 4), 400, "wrong_name"}, {"shop", deletion(hidden, 4), 400, "wrong_name"},
		{"shop", deletion("shop", 3), 409, "box_changed"}, {"plugin-vault", deletion("plugin-vault", 4), 403, "plugin_managed"}, {"portal", deletion("portal", 4), 403, "own_box"},
		{"shop", asJSON(DeleteBoxRequest{"shop", "", 4}), 403, "wrong_password"}, {"shop", asJSON(DeleteBoxRequest{"shop", hidden, 4}), 403, "wrong_password"}, {"shop", asJSON(DeleteBoxRequest{"shop", "wrong", 4}), 403, "wrong_password"},
		{"shop", deletion("shop", 4), 429, "too_many_attempts"},
	} {
		if got := code(t, p.want(c, "POST", "/api/boxes/"+x.box+"/delete", x.body, x.status)); got != x.code {
			t.Errorf("%s %s: %s, want %s", x.box, x.body, got, x.code)
		}
	}
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	name, wrong := "admin shop refused: revision 4: the typed name is another", "admin shop refused: revision 4: wrong password"
	wantLog(t, deleteLog(t, p), name, name, name, name, name, "admin shop refused: revision 3: the Box had changed", "admin plugin-vault refused: revision 4: managed by a plugin",
		"admin portal refused: revision 4: the portal's own Box", wrong, wrong, wrong, "admin shop refused: revision 4: too many wrong passwords")
}

func TestDeleteBoxErrors(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		change    func(*deletingCluster)
		err       error
		status    int
		code, end string
		calls     int
	}{
		// After the portal looked at it.
		{func(c *deletingCluster) { c.revision++ }, nil, 409, "box_changed", "refused: revision 4: the Box had changed", 1},
		{func(c *deletingCluster) { c.gone = true }, nil, 404, "no_box", "refused: revision 4: no such Box", 1},
		{func(c *deletingCluster) { c.old = true }, nil, 502, "cluster_too_old", "refused: revision 4: Kontiner is too old", 1},
		{nil, &sdk.APIError{Status: 404, Code: "not_found"}, 404, "no_box", "refused: revision 4: no such Box", 1},
		{nil, &sdk.APIError{Status: 409, Code: "conflict", Message: "busy"}, 409, "box_busy", "refused: revision 4: another change was in progress", 1},
		{nil, &sdk.TransportError{Err: errors.New("dial " + hidden)}, 502, "result_unknown", "unknown: revision 4: the master did not answer", 1},
		{nil, &sdk.APIError{Status: 500, Code: "internal", Message: hidden}, 502, "cluster_error", "failed: revision 4: the master answered with an error", 1},
	} {
		cluster := &deletingCluster{changingCluster: newChanging(), change: x.change}
		cluster.scaleErr = x.err
		p := newPortal(t, cluster)
		got := p.want(p.signIn("admin"), "POST", deleteShop, deletion("shop", 4), x.status)
		if code(t, got) != x.code || strings.Contains(got, hidden) {
			t.Errorf("%v: %s", x.err, got)
		}
		if len(cluster.calls) != x.calls {
			t.Errorf("%v: the master got %q", x.err, cluster.calls)
		}
		wantLog(t, deleteLog(t, p), "admin shop "+x.end)
	}
}

func TestDeleteCheck(t *testing.T) {
	t.Parallel()
	cluster := &deletingCluster{changingCluster: newChanging()}
	p := newPortal(t, cluster)
	p.want(p.signIn("operator"), "GET", deleteShop, "", 403)
	c := p.signIn("admin")
	for _, old := range []bool{false, true} {
		cluster.set(func() { cluster.old = old })
		if got := strings.TrimSpace(p.want(c, "GET", deleteShop, "", 200)); got != fmt.Sprintf(`{"supported":%v}`, !old) {
			t.Errorf("old %v: %s", old, got)
		}
	}
	p.want(c, "GET", "/api/boxes/ghost/delete", "", 404)
	cluster.set(func() { cluster.scaleErr = &sdk.TransportError{Err: errors.New("dial " + hidden)} })
	if got := p.want(c, "GET", deleteShop, "", 502); strings.Contains(got, hidden) {
		t.Error(got)
	}
	if cluster.gone || len(deleteLog(t, p)) != 0 {
		t.Errorf("gone %v, log %q", cluster.gone, deleteLog(t, p))
	}
}
