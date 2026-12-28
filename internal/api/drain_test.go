package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

// drainCluster drains like a master: only at the version of its preview.
type drainCluster struct {
	*changingCluster
	version  string
	draining bool
	boxes    []string // each gets an operation
	err      error    // instead of the drain
	half     bool     // err comes after the node was marked
	leave    func()   // the browser goes away before the drain
	left     []sdk.DrainRemaining
	phase    string // of the last operation of each Box
}

var noSuchNode = &sdk.APIError{Status: 404, Code: "not_found"}

func (c *drainCluster) PreviewDrain(_ context.Context, node string) (p *sdk.DrainPreview, err error) {
	if node != "w1" {
		return nil, noSuchNode
	}
	c.set(func() {
		p = &sdk.DrainPreview{Node: node, Version: c.version, Draining: c.draining, Nodes: []sdk.DrainTarget{},
			Workloads: []sdk.DrainWorkload{{Box: "shop", Workload: "web", Downtime: true, Instances: []sdk.DrainInstance{{ID: "shop-web-1", Node: node, Outcome: sdk.DrainMoves}}}}}
	})
	return p, nil
}

func (c *drainCluster) GetDrain(_ context.Context, node string) (st *sdk.DrainStatus, err error) {
	if node != "w1" {
		return nil, noSuchNode
	}
	c.set(func() { st = &sdk.DrainStatus{Node: node, Draining: c.draining, Remaining: c.left} })
	return st, nil
}

func (c *drainCluster) DrainNode(ctx context.Context, node string, o sdk.DrainOptions) (st *sdk.DrainStatus, err error) {
	if c.leave != nil {
		c.leave()
		select {
		case <-ctx.Done():
		case <-time.After(300 * time.Millisecond):
		}
	}
	c.set(func() {
		c.calls = append(c.calls, node+" "+o.IfVersion)
		c.draining = c.draining || c.half
		if err = ctx.Err(); err != nil {
			return
		}
		if err = c.err; err != nil {
			return
		}
		if o.IfVersion != c.version {
			err = &sdk.APIError{Status: 412, Code: "conflict"}
			return
		}
		c.draining = true
		st = &sdk.DrainStatus{Node: node, Draining: true}
		for _, b := range c.boxes {
			id := "op-" + b
			c.operations[id] = &sdk.Result{OperationID: id, Box: b, Phase: sdk.PhaseRunning}
			st.Operations = append(st.Operations, id)
		}
	})
	return st, err
}

func (c *drainCluster) GetBox(_ context.Context, name string) (b *sdk.Box, err error) {
	c.set(func() { b = &sdk.Box{Name: name, LastOperationPhase: c.phase} })
	return b, nil
}

func newDrain(boxes ...string) *drainCluster {
	return &drainCluster{changingCluster: newChanging(), version: "v1", boxes: boxes, left: []sdk.DrainRemaining{}}
}

const drainW1 = "/api/nodes/w1/drain"

func drainAs(version, password string) string { return asJSON(DrainRequest{version, password}) }

func wantNodeLog(t *testing.T, p *portal, want ...string) {
	t.Helper()
	for range 200 {
		if len(nodeLog(t, p)) >= len(want) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	got := nodeLog(t, p)
	for _, l := range got {
		if strings.Contains(l, password) {
			t.Errorf("the log has the password: %s", l)
		}
	}
	wantLog(t, got, want...)
}

// One Box moves and the other fails: the log says which.
func TestDrain(t *testing.T) {
	t.Parallel()
	cluster := newDrain("blog", "shop")
	p := newPortal(t, cluster)
	go Follow(t.Context(), cluster, p.cfg.Log, 5*time.Millisecond)
	c := p.signIn("admin")
	if got := p.want(c, "GET", drainW1+"/preview", "", 200); !strings.Contains(got, `"version":"v1"`) || !strings.Contains(got, `"outcome":"moves"`) || !strings.Contains(got, `"downtime":true`) {
		t.Error(got)
	}
	if len(cluster.calls) != 0 || cluster.draining {
		t.Error("the preview started a drain")
	}
	if got := strings.TrimSpace(p.want(c, "POST", drainW1, drainAs("v1", password), 202)); got != `{"operations":[{"box":"blog","operation":"op-blog"},{"box":"shop","operation":"op-shop"}]}` {
		t.Error(got)
	}
	if got := p.want(c, "GET", drainW1, "", 200); !strings.Contains(got, `"draining":true`) {
		t.Error(got)
	}
	wantNodeLog(t, p, "admin drain node w1: started: Box blog", "admin drain node w1: started: Box shop")
	cluster.set(func() { cluster.operations["op-blog"].Phase = sdk.PhaseSucceeded })
	wantNodeLog(t, p, "admin drain node w1: started: Box blog", "admin drain node w1: started: Box shop", "admin drain node w1: succeeded: Box blog")
	cluster.set(func() { cluster.operations["op-shop"].Phase = sdk.PhaseFailed })
	wantNodeLog(t, p, "admin drain node w1: started: Box blog", "admin drain node w1: started: Box shop", "admin drain node w1: succeeded: Box blog", "admin drain node w1: failed: Box shop")
}

func TestDrainOfAnEmptyNode(t *testing.T) {
	t.Parallel()
	p := newPortal(t, newDrain())
	if got := strings.TrimSpace(p.want(p.signIn("admin"), "POST", drainW1, drainAs("v1", password), 202)); got != `{"operations":[]}` {
		t.Error(got)
	}
	wantNodeLog(t, p, "admin drain node w1: succeeded: no instance had to move")
}

func TestDrainRefused(t *testing.T) {
	t.Parallel()
	cluster := newDrain("shop")
	p := newPortal(t, cluster)
	for _, x := range [][2]string{{"POST", drainW1}, {"GET", drainW1}, {"GET", drainW1 + "/preview"}} {
		for _, who := range []string{"viewer", "operator", "shop-operator", "new-admin"} {
			p.want(p.signIn(who), x[0], x[1], drainAs("v1", password), 403)
		}
		p.want(p.browser(), x[0], x[1], drainAs("v1", password), 401)
	}
	c := p.signIn("admin")
	if res, _ := p.do(c, "POST", drainW1, drainAs("v1", password), "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"); res.StatusCode != 403 {
		t.Errorf("from another website: %d", res.StatusCode)
	}
	other := strings.Replace(drainW1, "w1", hidden, 1)
	for _, x := range []struct {
		method, path, body string
		status             int
		code               string
	}{
		{"POST", other, drainAs("v1", password), 404, "no_node"}, {"GET", other, "", 404, "no_node"}, {"GET", other + "/preview", "", 404, "no_node"},
		{"POST", drainW1, "", 400, "invalid"}, {"POST", drainW1, drainAs("", password), 400, "invalid"}, {"POST", drainW1, drainAs(strings.Repeat("x", 129), password), 400, "invalid"},
		{"POST", drainW1, drainAs("v1", ""), 403, "wrong_password"}, {"POST", drainW1, drainAs("v1", hidden), 403, "wrong_password"}, {"POST", drainW1, drainAs("v1", "wrong"), 403, "wrong_password"},
		{"POST", drainW1, drainAs("v1", password), 429, "too_many_attempts"},
	} {
		if got := code(t, p.want(c, x.method, x.path, x.body, x.status)); got != x.code {
			t.Errorf("%s %s %s: %s, want %s", x.method, x.path, x.body, got, x.code)
		}
	}
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	const wrong = "admin drain node w1: refused: wrong password"
	wantNodeLog(t, p, wrong, wrong, wrong, "admin drain node w1: refused: too many wrong passwords")
}

func TestDrainErrors(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		err       error
		half      bool
		status    int
		code, end string
	}{
		{&sdk.APIError{Status: 412, Code: "conflict", Message: hidden}, false, 409, "drain_changed", "refused: the preview was out of date"},
		{&sdk.APIError{Status: 409, Code: "conflict", Message: hidden}, false, 409, "boxes_busy", "refused: a Box was changing"},
		{fmt.Errorf("%w: "+hidden, sdk.ErrIncompatible), false, 502, "cluster_too_old", "refused: Kontiner is too old"},
		{noSuchNode, false, 404, "no_node", "refused: no such node"},
		{&sdk.TransportError{Err: errors.New("dial " + hidden)}, true, 502, "result_unknown", "unknown: the master did not answer"},
		{&sdk.APIError{Status: 500, Code: "internal", Message: hidden}, false, 502, "cluster_error", "failed: the master answered with an error"},
		{&sdk.APIError{Status: 500, Code: "internal", Message: hidden}, true, 502, "drain_partial", "unknown: the master answered with an error, and may have started for some Boxes"},
	} {
		cluster := newDrain("shop")
		cluster.err, cluster.half = x.err, x.half
		p := newPortal(t, cluster)
		if got := p.want(p.signIn("admin"), "POST", drainW1, drainAs("v1", password), x.status); code(t, got) != x.code || strings.Contains(got, hidden) {
			t.Errorf("%v: %s", x.err, got)
		}
		wantNodeLog(t, p, "admin drain node w1: "+x.end)
	}
	// The outcome changed after the user looked.
	cluster := newDrain("shop")
	p := newPortal(t, cluster)
	c := p.signIn("admin")
	p.want(c, "GET", drainW1+"/preview", "", 200)
	cluster.set(func() { cluster.version = "v2" })
	if got := code(t, p.want(c, "POST", drainW1, drainAs("v1", password), 409)); got != "drain_changed" || cluster.draining {
		t.Errorf("%s, draining %v", got, cluster.draining)
	}
	p.want(c, "POST", drainW1, drainAs("v2", password), 202)
	if want := []string{"w1 v1", "w1 v2"}; !slices.Equal(cluster.calls, want) {
		t.Errorf("the master got %q", cluster.calls)
	}
}

// The browser goes away while the master works: the log knows what started.
func TestDrainWithoutTheBrowser(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cluster := newDrain("shop")
	cluster.leave = cancel
	p := newPortal(t, cluster)
	c := p.signIn("admin")
	req, err := http.NewRequestWithContext(ctx, "POST", p.srv.URL+drainW1, strings.NewReader(drainAs("v1", password)))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if res, err := c.Do(req); err == nil {
		res.Body.Close()
		t.Fatal("the browser did not go away")
	}
	wantNodeLog(t, p, "admin drain node w1: started: Box shop")
}

// What is left and does not move any more, also after the page was closed.
func TestDrainStatus(t *testing.T) {
	t.Parallel()
	cluster := newDrain()
	cluster.draining = true
	cluster.left = []sdk.DrainRemaining{{Instance: "db-1", Box: "db", Blocked: "volumes"}, {Instance: "shop-1", Box: "shop"}, {Instance: "shop-2", Box: "shop"}}
	p := newPortal(t, cluster)
	c := p.signIn("admin")
	for phase, want := range map[string]string{sdk.PhaseRunning: `"stopped":[]`, sdk.PhaseFailed: `"stopped":["shop"]`} {
		cluster.set(func() { cluster.phase = phase })
		if got := p.want(c, "GET", drainW1, "", 200); !strings.Contains(got, want) || strings.Count(got, `"instance"`) != 3 {
			t.Errorf("%s: %s", phase, got)
		}
	}
}
