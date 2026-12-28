package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/db"
)

// changingCluster is a master that keeps revisions and operations.
type changingCluster struct {
	fakeCluster
	mu         sync.Mutex
	revision   int64
	replicas   int
	calls      []string // each Scale that reached it
	operations map[string]*sdk.Result
	scaleErr   error    // instead of the change
	race       func()   // runs as Scale arrives
	down       error    // for OperationResult
	asked      []string // operations
}

func newChanging() *changingCluster {
	return &changingCluster{revision: 4, replicas: 2, operations: map[string]*sdk.Result{"op-billing": {OperationID: "op-billing", Box: "billing", Phase: sdk.PhaseFailed, Reason: "private"}}}
}

func (c *changingCluster) GetBox(_ context.Context, name string) (*sdk.Box, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !slices.Contains([]string{"shop", "billing", "portal", "plugin-vault"}, name) {
		return nil, &sdk.APIError{Status: 404, Code: "not_found"}
	}
	return &sdk.Box{Name: name, Revision: c.revision, Workloads: []sdk.Workload{{Box: name, Name: "web", Image: "registry.example/web:1", Replicas: c.replicas}}}, nil
}

func (c *changingCluster) Scale(_ context.Context, box, workload string, replicas int, o sdk.PatchOptions) (*sdk.Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, fmt.Sprintf("%s/%s %d if %d", box, workload, replicas, o.IfRevision))
	if c.race != nil {
		c.race()
	}
	if c.scaleErr != nil {
		return nil, c.scaleErr
	}
	if o.IfRevision != 0 && o.IfRevision != c.revision { // as internal/api/boxes.go of Kontiner answers
		return nil, &sdk.APIError{Status: 412, Code: "conflict", Message: "stale revision"}
	}
	c.revision++
	c.replicas = replicas
	res := &sdk.Result{OperationID: fmt.Sprintf("op-%d", c.revision), Box: box, Revision: c.revision, Phase: sdk.PhaseRunning, Changed: true}
	c.operations[res.OperationID] = res
	return res, nil
}

func (c *changingCluster) SetImage(_ context.Context, box, workload, image string, o sdk.PatchOptions) (*sdk.Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, fmt.Sprintf("%s/%s %s if %d", box, workload, image, o.IfRevision))
	if c.race != nil {
		c.race()
	}
	if c.scaleErr != nil {
		return nil, c.scaleErr
	}
	if o.IfRevision != 0 && o.IfRevision != c.revision {
		return nil, &sdk.APIError{Status: 412, Code: "conflict", Message: "stale revision"}
	}
	c.revision++
	res := &sdk.Result{OperationID: fmt.Sprintf("op-%d", c.revision), Box: box, Revision: c.revision, Phase: sdk.PhaseRunning, Changed: true}
	c.operations[res.OperationID] = res
	return res, nil
}

func (c *changingCluster) PatchWorkload(_ context.Context, box, workload string, patch any, o sdk.PatchOptions) (*sdk.Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	fields, _ := patch.(map[string]any)
	at, err := time.Parse(time.RFC3339Nano, fmt.Sprint(fields["restartedAt"]))
	if len(fields) != 1 || err != nil || time.Since(at).Abs() > time.Minute {
		return nil, fmt.Errorf("not a restart: %v", patch)
	}
	c.calls = append(c.calls, fmt.Sprintf("%s/%s restart if %d", box, workload, o.IfRevision))
	if c.race != nil {
		c.race()
	}
	if c.scaleErr != nil {
		return nil, c.scaleErr
	}
	if o.IfRevision != 0 && o.IfRevision != c.revision {
		return nil, &sdk.APIError{Status: 412, Code: "conflict", Message: "stale revision"}
	}
	c.revision++
	res := &sdk.Result{OperationID: fmt.Sprintf("op-%d", c.revision), Box: box, Revision: c.revision, Phase: sdk.PhaseRunning, Changed: true}
	c.operations[res.OperationID] = res
	return res, nil
}

func (c *changingCluster) Rollback(_ context.Context, box string, to int64, o sdk.ActionOptions) (*sdk.Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.calls = append(c.calls, fmt.Sprintf("%s to %d if %d", box, to, o.IfRevision))
	if c.race != nil {
		c.race()
	}
	if c.scaleErr != nil {
		return nil, c.scaleErr
	}
	if o.IfRevision != 0 && o.IfRevision != c.revision {
		return nil, &sdk.APIError{Status: 412, Code: "conflict", Message: "stale revision"}
	}
	if to == 1 { // forgotten
		return nil, &sdk.APIError{Status: 404, Code: "not_found", Message: "store: key not found"}
	}
	c.revision++
	res := &sdk.Result{OperationID: fmt.Sprintf("op-%d", c.revision), Box: box, Revision: c.revision, Phase: sdk.PhaseRunning, Changed: true}
	c.operations[res.OperationID] = res
	return res, nil
}

func (c *changingCluster) OperationResult(_ context.Context, id string) (*sdk.Result, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asked = append(c.asked, id)
	if c.down != nil {
		return nil, c.down
	}
	if r := c.operations[id]; r != nil {
		x := *r
		return &x, nil
	}
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}

func (c *changingCluster) set(f func()) { c.mu.Lock(); defer c.mu.Unlock(); f() }

// scaled is what the activity log says about changes of the cluster, oldest first.
func scaled(t *testing.T, l audit.Log) []string {
	t.Helper()
	entries, err := l.List(t.Context(), 100, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range slices.Backward(entries) {
		if slices.Contains([]string{"scale", "roll back", "restart", "change image"}, e.Action) {
			if e.Source != "127.0.0.1" || e.At.IsZero() {
				t.Errorf("entry %+v", e)
			}
			out = append(out, e.User+" "+e.Target+" "+e.Result)
		}
	}
	return out
}

// eventually waits for the log of scaling to be want.
func eventually(t *testing.T, l audit.Log, want ...string) {
	t.Helper()
	var got []string
	for range 200 {
		if got = scaled(t, l); slices.Equal(got, want) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("log %q\nwant %q", got, want)
}

const scaleWeb = "/api/boxes/shop/workloads/web/scale"

func code(t *testing.T, body string) string {
	t.Helper()
	var e ErrorBody
	if err := json.Unmarshal([]byte(body), &e); err != nil || e.Error.Message == "" {
		t.Fatalf("not an error: %s", body)
	}
	return e.Error.Code
}

func TestScale(t *testing.T) {
	t.Parallel()
	for _, who := range []string{"operator", "admin", "shop-operator"} {
		cluster := newChanging()
		p := newPortal(t, cluster)
		go Follow(t.Context(), cluster, p.cfg.Log, 5*time.Millisecond)
		c := p.signIn(who)
		if got := strings.TrimSpace(p.want(c, "POST", scaleWeb, `{"replicas":3,"revision":4}`, 202)); got != `{"operation":"op-5"}` {
			t.Errorf("%s: %s", who, got)
		}
		if want := []string{"shop/web 3 if 4"}; !slices.Equal(cluster.calls, want) {
			t.Errorf("%s: the master got %q, want %q", who, cluster.calls, want)
		}
		if got := strings.TrimSpace(p.want(c, "GET", "/api/boxes/shop/operations/op-5", "", 200)); got != `{"phase":"Running","done":false,"reason":""}` {
			t.Errorf("%s: %s", who, got)
		}
		start := who + " shop/web started: replicas 2 -> 3"
		eventually(t, p.cfg.Log, start)
		cluster.set(func() { cluster.operations["op-5"].Phase = sdk.PhaseSucceeded })
		if got := strings.TrimSpace(p.want(c, "GET", "/api/boxes/shop/operations/op-5", "", 200)); got != `{"phase":"Succeeded","done":true,"reason":""}` {
			t.Errorf("%s: %s", who, got)
		}
		eventually(t, p.cfg.Log, start, who+" shop/web succeeded: replicas 2 -> 3")
		time.Sleep(50 * time.Millisecond) // the result is recorded once
		eventually(t, p.cfg.Log, start, who+" shop/web succeeded: replicas 2 -> 3")
	}
}

func TestScaleFails(t *testing.T) {
	t.Parallel()
	cluster := newChanging()
	p := newPortal(t, cluster)
	go Follow(t.Context(), cluster, p.cfg.Log, 5*time.Millisecond)
	c := p.signIn("operator")
	p.want(c, "POST", scaleWeb, `{"replicas":9,"revision":4}`, 202)
	cluster.set(func() {
		cluster.operations["op-5"].Phase, cluster.operations["op-5"].Reason = sdk.PhaseFailed, "no node has room"
	})
	if got := strings.TrimSpace(p.want(c, "GET", "/api/boxes/shop/operations/op-5", "", 200)); got != `{"phase":"Failed","done":true,"reason":"no node has room"}` {
		t.Error(got)
	}
	eventually(t, p.cfg.Log, "operator shop/web started: replicas 2 -> 9", "operator shop/web failed: replicas 2 -> 9")
	// The way back is the same action, from the revision that failed.
	p.want(c, "POST", scaleWeb, `{"replicas":2,"revision":5}`, 202)
}

func TestScaleConflict(t *testing.T) {
	t.Parallel()
	cluster := newChanging()
	p := newPortal(t, cluster)
	c := p.signIn("operator")
	// The user looked at revision 3; the Box is at 4.
	if got := code(t, p.want(c, "POST", scaleWeb, `{"replicas":3,"revision":3}`, 409)); got != "box_changed" {
		t.Error(got)
	}
	// Someone changes it between the portal's look and its request.
	cluster.set(func() { cluster.race = func() { cluster.revision = 7 } })
	if got := code(t, p.want(c, "POST", scaleWeb, `{"replicas":3,"revision":4}`, 409)); got != "box_changed" {
		t.Error(got)
	}
	if cluster.replicas != 2 || !slices.Equal(cluster.calls, []string{"shop/web 3 if 4"}) {
		t.Errorf("%d replicas, calls %q", cluster.replicas, cluster.calls)
	}
	refused := "operator shop/web refused: replicas 2 -> 3: the Box had changed"
	eventually(t, p.cfg.Log, refused, refused)
}

// Nobody without the right changes anything, and the master is not asked to.
func TestScaleNotAllowed(t *testing.T) {
	t.Parallel()
	cluster := newChanging()
	p := newPortal(t, cluster)
	const body = `{"replicas":3,"revision":4}`
	for _, x := range []struct {
		who, box string
		status   int
		code     string
	}{
		{"viewer", "shop", 403, "forbidden"}, {"shop-viewer", "shop", 403, "forbidden"}, {"shop-viewer", "billing", 403, "forbidden"},
		{"no-boxes", "shop", 403, "forbidden"}, {"new-admin", "shop", 403, "password_change_required"},
		{"shop-operator", "billing", 404, "not_found"}, {"shop-operator", "gone", 404, "not_found"}, {"operator", "ghost", 404, "not_found"},
		{"operator", "portal", 403, "forbidden"},
		{"operator", "plugin-vault", 403, "plugin_managed"}, {"admin", "plugin-vault", 403, "plugin_managed"},
	} {
		if got := code(t, p.want(p.signIn(x.who), "POST", "/api/boxes/"+x.box+"/workloads/web/scale", body, x.status)); got != x.code {
			t.Errorf("%s, %s: %s, want %s", x.who, x.box, got, x.code)
		}
	}
	p.want(p.browser(), "POST", scaleWeb, body, 401)
	limited := p.signIn("shop-operator")
	if other, missing := p.want(limited, "POST", "/api/boxes/billing/workloads/web/scale", body, 404), p.want(limited, "POST", "/api/boxes/ghost/workloads/web/scale", body, 404); other != missing {
		t.Errorf("another Box: %s, a missing one: %s", other, missing)
	}
	p.want(p.signIn("operator"), "POST", "/api/boxes/shop/workloads/ghost/scale", body, 404)
	if res, _ := p.do(p.signIn("operator"), "POST", scaleWeb, body, "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"); res.StatusCode != 403 {
		t.Errorf("from another website: %d", res.StatusCode)
	}
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	p.want(p.signIn("admin"), "POST", "/api/boxes/portal/workloads/web/scale", body, 202)
	eventually(t, p.cfg.Log, "operator portal/web refused: replicas 2 -> 3: the portal's own Box",
		"operator plugin-vault/web refused: replicas 2 -> 3: managed by a plugin", "admin plugin-vault/web refused: replicas 2 -> 3: managed by a plugin",
		"admin portal/web started: replicas 2 -> 3")
}

func TestScaleInvalid(t *testing.T) {
	t.Parallel()
	cluster := newChanging()
	p := newPortal(t, cluster)
	c := p.signIn("operator")
	for _, body := range []string{``, `{}`, `{"replicas":3}`, `{"revision":4}`, `{"replicas":-1,"revision":4}`, `{"replicas":1001,"revision":4}`,
		`{"replicas":1.5,"revision":4}`, `{"replicas":"3","revision":4}`, `{"replicas":3,"revision":0}`, `{"replicas":3,"revision":4,"image":"x"}`} {
		p.want(c, "POST", scaleWeb, body, 400)
	}
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	p.want(c, "POST", scaleWeb, `{"replicas":0,"revision":4}`, 202) // stops it
}

// What the master says no to. The messages are those of Kontiner.
func TestScaleRefusedByTheMaster(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		err          error
		status       int
		code, log    string
		shown, never string
	}{
		{&sdk.APIError{Status: 400, Code: "invalid", Message: "invalid workload patch: workload web is the agent of plugin vault, which manages it"},
			403, "plugin_managed", "refused: replicas 2 -> 3: managed by a plugin", "plugin manages this workload", "vault"},
		{&sdk.APIError{Status: 400, Code: "invalid", Message: "the patched workload is invalid", Problems: []string{"Workload web: replicas must be 0 or 1"}},
			400, "invalid", "refused: replicas 2 -> 3: not valid", "replicas must be 0 or 1", ""},
		{&sdk.APIError{Status: 409, Code: "conflict", Message: "another operation is in progress for box shop"},
			409, "box_busy", "refused: replicas 2 -> 3: another change was in progress", "still in progress", ""},
		{&sdk.TransportError{Err: errors.New("read tcp 10.1.2.3:6443: timeout")},
			502, "result_unknown", "unknown: replicas 2 -> 3: the master did not answer", "may have been made", "10.1.2.3"},
		{&sdk.APIError{Status: 500, Code: "internal", Message: "10.1.2.3"},
			502, "cluster_error", "failed: replicas 2 -> 3: the master answered with an error", "", "10.1.2.3"},
		{&sdk.APIError{Status: 401, Code: "unauthenticated", Message: "revoked"},
			502, "cluster_refused", "failed: replicas 2 -> 3: the master answered with an error", "", "revoked"},
	} {
		cluster := newChanging()
		cluster.scaleErr = x.err
		p := newPortal(t, cluster)
		body := p.want(p.signIn("operator"), "POST", scaleWeb, `{"replicas":3,"revision":4}`, x.status)
		if code(t, body) != x.code || !strings.Contains(body, x.shown) || x.never != "" && strings.Contains(body, x.never) {
			t.Errorf("%v: %s", x.err, body)
		}
		eventually(t, p.cfg.Log, "operator shop/web "+x.log)
		if ids, err := p.cfg.Log.Unfinished(t.Context()); err != nil || len(ids) != 0 {
			t.Errorf("%v: follows %q %v", x.err, ids, err)
		}
	}
}

func TestOperationKeepsToTheBox(t *testing.T) {
	t.Parallel()
	cluster := newChanging()
	p := newPortal(t, cluster)
	c := p.signIn("shop-operator")
	missing := p.want(c, "GET", "/api/boxes/shop/operations/ghost", "", 404)
	for _, id := range []string{"op-billing", "a%2Fb", "%2e%2e", strings.Repeat("a", 200)} {
		if got := p.want(c, "GET", "/api/boxes/shop/operations/"+id, "", 404); got != missing {
			t.Errorf("%s: %s", id, got)
		}
	}
	p.want(c, "GET", "/api/boxes/billing/operations/op-billing", "", 404)
	if want := []string{"ghost", "op-billing"}; !slices.Equal(cluster.asked, want) { // only what can be an ID
		t.Errorf("the master was asked for %q, want %q", cluster.asked, want)
	}
	p.want(p.signIn("operator"), "GET", "/api/boxes/billing/operations/op-billing", "", 200)
	p.want(p.signIn("viewer"), "GET", "/api/boxes/billing/operations/op-billing", "", 403)
}

// A restart of the portal, or a master that is away, loses no result.
func TestFollowAfterARestart(t *testing.T) {
	t.Parallel()
	dir, cluster := t.TempDir(), newChanging()
	cluster.operations["op-5"] = &sdk.Result{Box: "shop", Phase: sdk.PhaseRunning}
	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	e := audit.Entry{At: time.Now(), User: "operator", Action: "scale", Target: "shop/web", Source: "127.0.0.1"}
	audit.Log{DB: d}.Start(t.Context(), e, "op-5", "replicas 2 -> 3")
	audit.Log{DB: d}.Start(t.Context(), e, "op-lost", "replicas 3 -> 4")
	d.Close()
	if d, err = db.Open(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	l := audit.Log{DB: d}
	cluster.down = &sdk.TransportError{Err: errors.New("refused")}
	go Follow(t.Context(), cluster, l, 5*time.Millisecond)
	started := []string{"operator shop/web started: replicas 2 -> 3", "operator shop/web started: replicas 3 -> 4"}
	time.Sleep(50 * time.Millisecond)
	eventually(t, l, started...)
	cluster.set(func() { cluster.down = nil })
	lost := append(started, "operator shop/web unknown, the master no longer has the operation: replicas 3 -> 4")
	eventually(t, l, lost...)
	cluster.set(func() { cluster.operations["op-5"].Phase = sdk.PhaseAborted })
	eventually(t, l, append(lost, "operator shop/web aborted: replicas 2 -> 3")...)
}

const rollbackShop = "/api/boxes/shop/rollback"

func TestRollback(t *testing.T) {
	t.Parallel()
	for _, who := range []string{"operator", "admin", "shop-operator"} {
		for phase, result := range map[string]string{sdk.PhaseSucceeded: "succeeded", sdk.PhaseFailed: "failed"} {
			cluster := newChanging()
			p := newPortal(t, cluster)
			go Follow(t.Context(), cluster, p.cfg.Log, 5*time.Millisecond)
			c := p.signIn(who)
			if got := strings.TrimSpace(p.want(c, "POST", rollbackShop, `{"to":2,"revision":4}`, 202)); got != `{"operation":"op-5"}` {
				t.Errorf("%s: %s", who, got)
			}
			if want := []string{"shop to 2 if 4"}; !slices.Equal(cluster.calls, want) {
				t.Errorf("%s: the master got %q, want %q", who, cluster.calls, want)
			}
			start := who + " shop started: revision 4 to the content of 2"
			eventually(t, p.cfg.Log, start)
			cluster.set(func() { cluster.operations["op-5"].Phase = phase })
			eventually(t, p.cfg.Log, start, who+" shop "+result+": revision 4 to the content of 2")
		}
	}
}

func TestRollbackConflict(t *testing.T) {
	t.Parallel()
	cluster := newChanging()
	p := newPortal(t, cluster)
	c := p.signIn("operator")
	if got := code(t, p.want(c, "POST", rollbackShop, `{"to":2,"revision":3}`, 409)); got != "box_changed" {
		t.Error(got)
	}
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	// Someone is faster by a moment: the master refuses.
	cluster.set(func() { cluster.race = func() { cluster.revision = 5 } })
	if got := code(t, p.want(c, "POST", rollbackShop, `{"to":2,"revision":4}`, 409)); got != "box_changed" {
		t.Error(got)
	}
	if len(cluster.operations) != 1 { // op-billing
		t.Errorf("operations: %v", cluster.operations)
	}
	eventually(t, p.cfg.Log, "operator shop refused: revision 3 to the content of 2: the Box had changed",
		"operator shop refused: revision 4 to the content of 2: the Box had changed")
}

func TestRollbackNotAllowed(t *testing.T) {
	t.Parallel()
	cluster := newChanging()
	p := newPortal(t, cluster)
	const body = `{"to":2,"revision":4}`
	for _, x := range []struct {
		who, box string
		status   int
		code     string
	}{
		{"viewer", "shop", 403, "forbidden"}, {"shop-viewer", "shop", 403, "forbidden"}, {"new-admin", "shop", 403, "password_change_required"},
		{"shop-operator", "billing", 404, "not_found"}, {"operator", "ghost", 404, "not_found"},
		{"operator", "portal", 403, "forbidden"}, {"operator", "plugin-vault", 403, "plugin_managed"}, {"admin", "plugin-vault", 403, "plugin_managed"},
	} {
		if got := code(t, p.want(p.signIn(x.who), "POST", "/api/boxes/"+x.box+"/rollback", body, x.status)); got != x.code {
			t.Errorf("%s, %s: %s, want %s", x.who, x.box, got, x.code)
		}
	}
	p.want(p.browser(), "POST", rollbackShop, body, 401)
	c := p.signIn("operator")
	for _, body := range []string{``, `{}`, `{"to":2}`, `{"revision":4}`, `{"to":0,"revision":4}`, `{"to":-1,"revision":4}`, `{"to":4,"revision":4}`, `{"to":5,"revision":4}`} {
		p.want(c, "POST", rollbackShop, body, 400)
	}
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	p.want(p.signIn("admin"), "POST", "/api/boxes/portal/rollback", body, 202)
}

func TestRollbackRefusedByTheMaster(t *testing.T) {
	t.Parallel()
	cluster := newChanging()
	p := newPortal(t, cluster)
	c := p.signIn("operator")
	if got := code(t, p.want(c, "POST", rollbackShop, `{"to":1,"revision":4}`, 404)); got != "no_revision" {
		t.Error(got)
	}
	log := []string{"operator shop refused: revision 4 to the content of 1: no such revision"}
	for _, x := range []struct {
		err       error
		status    int
		code, log string
	}{
		{&sdk.APIError{Status: 409, Code: "conflict", Message: "another operation is in progress for this box"}, 409, "box_busy", "refused: revision 4 to the content of 2: another change was in progress"},
		{&sdk.APIError{Status: 400, Code: "invalid", Message: "invalid manifest", Problems: []string{"Config app is gone"}}, 400, "invalid", "refused: revision 4 to the content of 2: not valid"},
		{fmt.Errorf("%w: upgrade it", sdk.ErrIncompatible), 502, "cluster_too_old", "refused: revision 4 to the content of 2: Kontiner is too old"},
		{&sdk.TransportError{Err: errors.New("timeout")}, 502, "result_unknown", "unknown: revision 4 to the content of 2: the master did not answer"},
	} {
		cluster.set(func() { cluster.scaleErr = x.err })
		if got := code(t, p.want(c, "POST", rollbackShop, `{"to":2,"revision":4}`, x.status)); got != x.code {
			t.Errorf("%v: %s", x.err, got)
		}
		log = append(log, "operator shop "+x.log)
	}
	eventually(t, p.cfg.Log, log...)
}

const restartWeb = "/api/boxes/shop/workloads/web/restart"

func TestRestart(t *testing.T) {
	t.Parallel()
	for _, who := range []string{"operator", "admin", "shop-operator"} {
		for phase, result := range map[string]string{sdk.PhaseSucceeded: "succeeded", sdk.PhaseFailed: "failed"} {
			cluster := newChanging()
			p := newPortal(t, cluster)
			go Follow(t.Context(), cluster, p.cfg.Log, 5*time.Millisecond)
			if got := strings.TrimSpace(p.want(p.signIn(who), "POST", restartWeb, `{"revision":4}`, 202)); got != `{"operation":"op-5"}` {
				t.Errorf("%s: %s", who, got)
			}
			if want := []string{"shop/web restart if 4"}; !slices.Equal(cluster.calls, want) {
				t.Errorf("%s: the master got %q, want %q", who, cluster.calls, want)
			}
			start := who + " shop/web started: all instances, from revision 4"
			eventually(t, p.cfg.Log, start)
			cluster.set(func() { cluster.operations["op-5"].Phase = phase })
			eventually(t, p.cfg.Log, start, who+" shop/web "+result+": all instances, from revision 4")
			entries, err := p.cfg.Log.List(t.Context(), 100, 0, "")
			if err != nil || entries[0].Action != "restart" || entries[1].Action != "restart" { // newest first
				t.Errorf("%s: %+v %v", who, entries, err)
			}
		}
	}
}

func TestRestartConflict(t *testing.T) {
	t.Parallel()
	cluster := newChanging()
	p := newPortal(t, cluster)
	c := p.signIn("operator")
	if got := code(t, p.want(c, "POST", restartWeb, `{"revision":3}`, 409)); got != "box_changed" {
		t.Error(got)
	}
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	cluster.set(func() { cluster.race = func() { cluster.revision = 5 } }) // faster by a moment
	if got := code(t, p.want(c, "POST", restartWeb, `{"revision":4}`, 409)); got != "box_changed" {
		t.Error(got)
	}
	if len(cluster.operations) != 1 { // op-billing
		t.Errorf("operations: %v", cluster.operations)
	}
	eventually(t, p.cfg.Log, "operator shop/web refused: all instances, from revision 3: the Box had changed",
		"operator shop/web refused: all instances, from revision 4: the Box had changed")
}

func TestRestartNotAllowed(t *testing.T) {
	t.Parallel()
	cluster := newChanging()
	p := newPortal(t, cluster)
	const body = `{"revision":4}`
	for _, x := range []struct {
		who, workload string
		status        int
		code          string
	}{
		{"viewer", "shop/workloads/web", 403, "forbidden"}, {"shop-viewer", "shop/workloads/web", 403, "forbidden"},
		{"new-admin", "shop/workloads/web", 403, "password_change_required"},
		{"shop-operator", "billing/workloads/web", 404, "not_found"}, {"operator", "ghost/workloads/web", 404, "not_found"},
		{"operator", "shop/workloads/ghost", 404, "not_found"}, {"operator", "portal/workloads/web", 403, "forbidden"},
		{"operator", "plugin-vault/workloads/web", 403, "plugin_managed"}, {"admin", "plugin-vault/workloads/web", 403, "plugin_managed"},
	} {
		if got := code(t, p.want(p.signIn(x.who), "POST", "/api/boxes/"+x.workload+"/restart", body, x.status)); got != x.code {
			t.Errorf("%s, %s: %s, want %s", x.who, x.workload, got, x.code)
		}
	}
	p.want(p.browser(), "POST", restartWeb, body, 401)
	c := p.signIn("operator")
	for _, body := range []string{``, `{}`, `{"revision":0}`, `{"revision":-1}`, `{"revision":4,"image":"x"}`} {
		p.want(c, "POST", restartWeb, body, 400)
	}
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	// A plugin's agent in another Box, as the master refuses it.
	cluster.set(func() {
		cluster.scaleErr = &sdk.APIError{Status: 400, Code: "invalid", Message: "workload web is the agent of plugin vault, which manages it"}
	})
	if got := code(t, p.want(c, "POST", restartWeb, body, 403)); got != "plugin_managed" {
		t.Error(got)
	}
	cluster.set(func() { cluster.scaleErr = nil })
	p.want(p.signIn("admin"), "POST", "/api/boxes/portal/workloads/web/restart", body, 202)
}

const imageWeb = "/api/boxes/shop/workloads/web/image"

func TestSetImage(t *testing.T) {
	t.Parallel()
	digest := "@sha256:" + strings.Repeat("0a", 32)
	for i, image := range []string{"registry.example/web:2", "registry.example:5000/team/web" + digest, "registry.example/web:2" + digest} {
		who := []string{"operator", "admin", "shop-operator"}[i]
		for phase, result := range map[string]string{sdk.PhaseSucceeded: "succeeded", sdk.PhaseFailed: "failed"} {
			cluster := newChanging()
			p := newPortal(t, cluster)
			go Follow(t.Context(), cluster, p.cfg.Log, 5*time.Millisecond)
			if got := strings.TrimSpace(p.want(p.signIn(who), "POST", imageWeb, `{"image":"`+image+`","revision":4}`, 202)); got != `{"operation":"op-5"}` {
				t.Errorf("%s: %s", who, got)
			}
			if want := []string{"shop/web " + image + " if 4"}; !slices.Equal(cluster.calls, want) {
				t.Errorf("%s: the master got %q, want %q", who, cluster.calls, want)
			}
			change := ": image registry.example/web:1 -> " + image
			eventually(t, p.cfg.Log, who+" shop/web started"+change)
			cluster.set(func() { cluster.operations["op-5"].Phase = phase })
			eventually(t, p.cfg.Log, who+" shop/web started"+change, who+" shop/web "+result+change)
			entries, err := p.cfg.Log.List(t.Context(), 100, 0, "")
			if err != nil || entries[0].Action != "change image" || entries[1].Action != "change image" {
				t.Errorf("%s: %+v %v", who, entries, err)
			}
		}
	}
}

func TestSetImageConflict(t *testing.T) {
	t.Parallel()
	cluster := newChanging()
	p := newPortal(t, cluster)
	c := p.signIn("operator")
	// The same image as now, but the user saw another one before.
	for _, image := range []string{"registry.example/web:2", "registry.example/web:1"} {
		if got := code(t, p.want(c, "POST", imageWeb, `{"image":"`+image+`","revision":3}`, 409)); got != "box_changed" {
			t.Error(got)
		}
	}
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	cluster.set(func() { cluster.race = func() { cluster.revision = 5 } }) // faster by a moment
	if got := code(t, p.want(c, "POST", imageWeb, `{"image":"registry.example/web:2","revision":4}`, 409)); got != "box_changed" {
		t.Error(got)
	}
	if len(cluster.operations) != 1 { // op-billing
		t.Errorf("operations: %v", cluster.operations)
	}
}

func TestSetImageNotAllowed(t *testing.T) {
	t.Parallel()
	cluster := newChanging()
	p := newPortal(t, cluster)
	const body = `{"image":"registry.example/web:2","revision":4}`
	for _, x := range []struct {
		who, workload string
		status        int
		code          string
	}{
		{"viewer", "shop/workloads/web", 403, "forbidden"}, {"shop-viewer", "shop/workloads/web", 403, "forbidden"},
		{"new-admin", "shop/workloads/web", 403, "password_change_required"},
		{"shop-operator", "billing/workloads/web", 404, "not_found"}, {"operator", "ghost/workloads/web", 404, "not_found"},
		{"operator", "shop/workloads/ghost", 404, "not_found"}, {"operator", "portal/workloads/web", 403, "forbidden"},
		{"operator", "plugin-vault/workloads/web", 403, "plugin_managed"}, {"admin", "plugin-vault/workloads/web", 403, "plugin_managed"},
	} {
		if got := code(t, p.want(p.signIn(x.who), "POST", "/api/boxes/"+x.workload+"/image", body, x.status)); got != x.code {
			t.Errorf("%s, %s: %s, want %s", x.who, x.workload, got, x.code)
		}
	}
	p.want(p.browser(), "POST", imageWeb, body, 401)
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	// A plugin's agent in another Box, as the master refuses it.
	cluster.set(func() {
		cluster.scaleErr = &sdk.APIError{Status: 400, Code: "invalid", Message: "workload web is the agent of plugin vault, which manages it"}
	})
	if got := code(t, p.want(p.signIn("operator"), "POST", imageWeb, body, 403)); got != "plugin_managed" {
		t.Error(got)
	}
	cluster.set(func() { cluster.scaleErr = nil })
	p.want(p.signIn("admin"), "POST", "/api/boxes/portal/workloads/web/image", body, 202)
}

func TestSetImageInvalid(t *testing.T) {
	t.Parallel()
	cluster := newChanging()
	p := newPortal(t, cluster)
	c := p.signIn("operator")
	for _, image := range []string{"", " ", "web", "web:2", "nginx:latest", "registry.example/web:", "registry.example/web:2 ", "registry.example/web:a b", `registry.example/web:2\nx`,
		"https://registry.example/web:2", "user:dummy-Passw0rd@registry.example/web:2", "registry.example/web@sha256:0a", "registry.example/web@sha256:" + strings.Repeat("0A", 32),
		"registry.example/web:" + strings.Repeat("a", 129), "registry.example/" + strings.Repeat("a", 512), "registry.example/web:1"} {
		p.want(c, "POST", imageWeb, `{"image":"`+image+`","revision":4}`, 400)
	}
	for _, body := range []string{``, `{}`, `{"image":"registry.example/web:2"}`, `{"image":"registry.example/web:2","revision":0}`, `{"image":"registry.example/web:2","revision":4,"replicas":1}`} {
		p.want(c, "POST", imageWeb, body, 400)
	}
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	eventually(t, p.cfg.Log) // nothing that was typed is in the log
}
