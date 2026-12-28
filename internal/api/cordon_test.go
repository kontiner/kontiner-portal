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

// nodeCluster cordons like a master: the same change again is no error.
type nodeCluster struct {
	*changingCluster
	node   sdk.Node
	change func(*nodeCluster) error // runs as the change arrives
	leave  func()                   // the browser goes away before the change is made
}

func (c *nodeCluster) ListNodes(context.Context) (nodes []sdk.Node, err error) {
	c.set(func() { nodes = []sdk.Node{{Name: "other"}, c.node} })
	return nodes, c.err
}

func (c *nodeCluster) do(ctx context.Context, call string, cordoned bool) (n *sdk.Node, err error) {
	if c.leave != nil {
		c.leave()
		select {
		case <-ctx.Done():
		case <-time.After(300 * time.Millisecond):
		}
	}
	c.set(func() {
		c.calls = append(c.calls, call)
		if c.change != nil {
			if err = c.change(c); err != nil {
				return
			}
		}
		if err = ctx.Err(); err != nil {
			return
		}
		c.node.Cordoned = cordoned
		c.node.Draining = c.node.Draining && cordoned
		n = new(c.node)
	})
	return n, err
}

func (c *nodeCluster) CordonNode(ctx context.Context, node string) (*sdk.Node, error) {
	return c.do(ctx, "cordon "+node, true)
}

func (c *nodeCluster) UncordonNode(ctx context.Context, node string) (*sdk.Node, error) {
	return c.do(ctx, "uncordon "+node, false)
}

const cordonW1, uncordonW1 = "/api/nodes/w1/cordon", "/api/nodes/w1/uncordon"

// nodeLog is what the activity log says about nodes, oldest first.
func nodeLog(t *testing.T, p *portal) []string {
	t.Helper()
	entries, err := p.cfg.Log.List(t.Context(), 100, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range slices.Backward(entries) {
		if s := fmt.Sprint(e); strings.Contains(s, hidden) {
			t.Errorf("the log has too much: %+v", e)
		}
		if strings.HasSuffix(e.Action, " node") {
			out = append(out, e.User+" "+e.Action+" "+e.Target+": "+e.Result)
		}
	}
	return out
}

func TestCordon(t *testing.T) {
	t.Parallel()
	cluster := &nodeCluster{changingCluster: newChanging(), node: sdk.Node{Name: "w1"}}
	p := newPortal(t, cluster)
	c := p.signIn("admin")
	is := func(cordoned, draining bool) {
		t.Helper()
		if n := cluster.node; n.Cordoned != cordoned || n.Draining != draining {
			t.Errorf("cordoned %v, draining %v", n.Cordoned, n.Draining)
		}
	}
	for range 2 {
		p.want(c, "POST", cordonW1, "", 204)
		is(true, false)
	}
	for range 2 {
		p.want(c, "POST", uncordonW1, `{}`, 204)
		is(false, false)
	}
	// A drain that the user did not see goes on.
	cluster.set(func() { cluster.node.Cordoned, cluster.node.Draining = true, true })
	if got := code(t, p.want(c, "POST", uncordonW1, `{"endDrain":false}`, 409)); got != "node_draining" {
		t.Error(got)
	}
	is(true, true)
	p.want(c, "POST", cordonW1, "", 204)
	is(true, true)
	p.want(c, "POST", uncordonW1, `{"endDrain":true}`, 204)
	is(false, false)
	if want := []string{"cordon w1", "cordon w1", "uncordon w1", "uncordon w1", "cordon w1", "uncordon w1"}; !slices.Equal(cluster.calls, want) {
		t.Errorf("the master got %q", cluster.calls)
	}
	wantLog(t, nodeLog(t, p), "admin cordon node w1: succeeded", "admin cordon node w1: succeeded: it was cordoned already",
		"admin uncordon node w1: succeeded", "admin uncordon node w1: succeeded: it was not cordoned",
		"admin uncordon node w1: refused: it was draining", "admin cordon node w1: succeeded: it was cordoned already",
		"admin uncordon node w1: succeeded: this also ended its drain")
}

func TestCordonRefused(t *testing.T) {
	t.Parallel()
	cluster := &nodeCluster{changingCluster: newChanging(), node: sdk.Node{Name: "w1"}}
	p := newPortal(t, cluster)
	for _, path := range []string{cordonW1, uncordonW1} {
		for _, who := range []string{"viewer", "operator", "shop-operator", "new-admin"} {
			p.want(p.signIn(who), "POST", path, `{}`, 403)
		}
		p.want(p.browser(), "POST", path, `{}`, 401)
		c := p.signIn("admin")
		if res, _ := p.do(c, "POST", path, `{}`, "Origin", "https://evil.example", "Sec-Fetch-Site", "cross-site"); res.StatusCode != 403 {
			t.Errorf("from another website: %d", res.StatusCode)
		}
		if got := code(t, p.want(c, "POST", strings.Replace(path, "w1", hidden, 1), `{}`, 404)); got != "no_node" {
			t.Error(got)
		}
	}
	p.want(p.signIn("admin"), "POST", uncordonW1, ``, 400)
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	wantLog(t, nodeLog(t, p))
}

func TestCordonErrors(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		err       error
		status    int
		code, end string
	}{
		{&sdk.APIError{Status: 404, Code: "not_found"}, 404, "no_node", "refused: no such node"},
		{&sdk.TransportError{Err: errors.New("dial " + hidden)}, 502, "result_unknown", "unknown: the master did not answer"},
		{&sdk.APIError{Status: 500, Code: "internal", Message: hidden}, 502, "cluster_error", "failed: the master answered with an error"},
		{&sdk.APIError{Status: 403, Code: "forbidden", Message: hidden}, 502, "cluster_refused", "failed: the master answered with an error"},
	} {
		cluster := &nodeCluster{changingCluster: newChanging(), node: sdk.Node{Name: "w1"}, change: func(*nodeCluster) error { return x.err }}
		p := newPortal(t, cluster)
		c := p.signIn("admin")
		for _, path := range []string{cordonW1, uncordonW1} {
			if got := p.want(c, "POST", path, `{}`, x.status); code(t, got) != x.code || strings.Contains(got, hidden) {
				t.Errorf("%v: %s", x.err, got)
			}
		}
		wantLog(t, nodeLog(t, p), "admin cordon node w1: "+x.end, "admin uncordon node w1: "+x.end)
	}
	// The master does not answer the first question: nothing is changed.
	cluster := &nodeCluster{changingCluster: newChanging()}
	cluster.err = &sdk.TransportError{Err: errors.New("dial " + hidden)}
	p := newPortal(t, cluster)
	if got := p.want(p.signIn("admin"), "POST", cordonW1, "", 502); code(t, got) != "cluster_unreachable" || len(cluster.calls) != 0 {
		t.Errorf("%s, the master got %q", got, cluster.calls)
	}
}

// The browser goes away while the master works: the change is still made, and
// the log knows its result.
func TestCordonWithoutTheBrowser(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cluster := &nodeCluster{changingCluster: newChanging(), node: sdk.Node{Name: "w1"}, leave: cancel}
	p := newPortal(t, cluster)
	c := p.signIn("admin")
	req, err := http.NewRequestWithContext(ctx, "POST", p.srv.URL+cordonW1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res, err := c.Do(req); err == nil {
		res.Body.Close()
		t.Fatal("the browser did not go away")
	}
	for end := time.Now().Add(5 * time.Second); len(nodeLog(t, p)) == 0 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	wantLog(t, nodeLog(t, p), "admin cordon node w1: succeeded")
}
