package api

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

var errTest = errors.New("dial tcp 10.1.2.3:6443: refused")

func TestNodes(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	p := newPortal(t, fakeCluster{nodes: []sdk.Node{
		{Name: "w1", Arch: "amd64", LastHeartbeat: now, Address: "10.9.8.7", Labels: map[string]string{"zone": "secret-zone"},
			Allocatable:   sdk.Resources{CPUMillis: 2000, MemBytes: 4 << 30},
			FreeDiskBytes: 5e10, AgentVersion: "v0.1.50", Volumes: []string{"secret-volume"}},
		{Name: "w2", LastHeartbeat: now.Add(-time.Minute), Cordoned: true},
		{Name: "w3", LastHeartbeat: now, Fenced: true},
		{Name: "w4"}, // never reported
	}})
	for _, who := range []string{"viewer", "operator", "admin"} {
		body := p.want(p.signIn(who), "GET", "/api/nodes", "", 200)
		var list NodeList
		if err := json.Unmarshal([]byte(body), &list); err != nil || len(list.Items) != 4 {
			t.Fatalf("%s: %s %v", who, body, err)
		}
		for i, ready := range []bool{true, false, false, false} {
			if n := list.Items[i]; n.Ready != ready {
				t.Errorf("%s: %s ready %v", who, n.Name, n.Ready)
			}
		}
		if n := list.Items[0]; n.Allocatable.CPUMillis != 2000 || n.FreeDiskBytes != 5e10 || !n.LastHeartbeat.Equal(now) {
			t.Errorf("%s: %+v", who, n)
		}
		if strings.Contains(body, "secret") || strings.Contains(body, "10.9.8.7") || strings.Contains(body, "0001-01-01") || strings.Contains(body, "allocated") {
			t.Errorf("%s: %s", who, body)
		}
	}
	// Limited to some Boxes, or to none.
	for _, who := range []string{"shop-viewer", "shop-operator", "no-boxes"} {
		if body := p.want(p.signIn(who), "GET", "/api/nodes", "", 403); strings.Contains(body, "w1") {
			t.Errorf("%s: %s", who, body)
		}
	}
}

func TestNoNodes(t *testing.T) {
	t.Parallel()
	p := newPortal(t, fakeCluster{})
	if got := strings.TrimSpace(p.want(p.signIn("viewer"), "GET", "/api/nodes", "", 200)); got != `{"items":[]}` {
		t.Errorf("no nodes: %s", got)
	}
}

// A limit that is set while the page is open counts at once, and the page
// can learn of it from the session.
func TestNodesTakenAway(t *testing.T) {
	t.Parallel()
	p := newPortal(t, fakeCluster{})
	admin, c := p.signIn("admin"), p.signIn("viewer")
	p.want(c, "GET", "/api/nodes", "", 200)
	p.want(admin, "PUT", "/api/users/viewer", `{"role":"viewer","boxes":["shop"],"disabled":false}`, 204)
	p.want(c, "GET", "/api/nodes", "", 403)
	if got := p.want(c, "GET", "/api/session", "", 200); !strings.Contains(got, `"boxes":["shop"]`) {
		t.Errorf("session: %s", got)
	}
	p.want(admin, "PUT", "/api/users/viewer", `{"role":"viewer","boxes":null,"disabled":false}`, 204)
	p.want(c, "GET", "/api/nodes", "", 200)
}

func TestNodesClusterDown(t *testing.T) {
	t.Parallel()
	p := newPortal(t, fakeCluster{err: &sdk.TransportError{Err: errTest}})
	if got := p.want(p.signIn("viewer"), "GET", "/api/nodes", "", 502); strings.Contains(got, errTest.Error()) {
		t.Errorf("master down: %s", got)
	}
}
