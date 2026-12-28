package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

// historyCluster has the Boxes of detailCluster, each with total revisions.
type historyCluster struct {
	detailCluster
	total int64
	err   error
	got   []string // Boxes whose revisions were asked for
}

const private = "dummy-Passw0rd"

func (c *historyCluster) ListRevisions(_ context.Context, box string, o sdk.RevisionOptions) (*sdk.RevisionPage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, box)
	if c.err != nil {
		return nil, c.err
	}
	top := c.total
	if o.Before > 0 {
		top = min(top, o.Before-1)
	}
	p := &sdk.RevisionPage{}
	for n := top; n > 0; n-- {
		if len(p.Items) == o.Limit {
			p.Next = n + 1
			break
		}
		p.Items = append(p.Items, sdk.Revision{Revision: n, Current: n == c.total, LastSucceeded: n == c.total-1, CreatedAt: time.Date(2026, 12, 28, 1, 2, 3, 0, time.UTC),
			Operation: "op-1", Caller: "kontiner:deployers/ci", Action: sdk.ActionApply, Phase: sdk.PhaseFailed, Reason: "exit code 1",
			Changes: []sdk.RevisionChange{{Kind: "Workload", Name: "web", Change: sdk.ChangeChanged, Fields: []sdk.FieldChange{
				// A cluster that sends too much.
				{Name: "env", From: private, To: private}, {Name: "secretContents", To: private}, {Name: "args", To: private},
				{Name: "image", From: "web:1", To: "web:2"}, {Name: "job.env", To: private}}},
				{Kind: "Volume", Name: "data", Change: sdk.ChangeAdded}}})
	}
	return p, nil
}

func TestHistoryForEveryRole(t *testing.T) {
	t.Parallel()
	p := newPortal(t, &historyCluster{total: 1})
	want := `{"items":[{"revision":1,"createdAt":"2026-12-28T01:02:03Z","current":true,"lastSucceeded":false,"caller":"kontiner:deployers/ci","action":"apply","phase":"Failed","reason":"exit code 1","changes":[` +
		`{"kind":"Workload","name":"web","change":"changed","fields":[{"name":"env"},{"name":"secretContents"},{"name":"args"},{"name":"image","from":"web:1","to":"web:2"},{"name":"job.env"}]},` +
		`{"kind":"Volume","name":"data","change":"added","fields":[]}]}],"next":0}`
	for _, who := range []string{"viewer", "operator", "admin", "shop-viewer", "shop-operator"} {
		if got := strings.TrimSpace(p.want(p.signIn(who), "GET", "/api/boxes/shop/revisions", "", 200)); got != want {
			t.Errorf("%s: %s\nwant %s", who, got, want)
		}
	}
	p.want(p.browser(), "GET", "/api/boxes/shop/revisions", "", 401)
	p.want(p.signIn("new-admin"), "GET", "/api/boxes/shop/revisions", "", 403)
}

func TestHistoryPages(t *testing.T) {
	t.Parallel()
	for total, pages := range map[int64][]int{0: {0}, 1: {1}, 50: {50}, 51: {50, 1}, 120: {50, 50, 20}} {
		p := newPortal(t, &historyCluster{total: total})
		c := p.signIn("shop-viewer")
		next, path := total, "/api/boxes/shop/revisions"
		for i, want := range pages {
			body := p.want(c, "GET", path, "", 200)
			var h History
			if err := json.Unmarshal([]byte(body), &h); err != nil || h.Items == nil || len(h.Items) != want || (h.Next == 0) != (i == len(pages)-1) {
				t.Fatalf("%d revisions, page %d: %d, next %d, %v", total, i, len(h.Items), h.Next, err)
			}
			for _, r := range h.Items {
				if r.Revision != next {
					t.Fatalf("%d revisions: got %d, want %d", total, r.Revision, next)
				}
				next--
			}
			path = fmt.Sprintf("/api/boxes/shop/revisions?before=%d", h.Next)
		}
		if next != 0 {
			t.Errorf("%d revisions: %d not shown", total, next)
		}
		for _, bad := range []string{"0", "-1", "x", "1.5", "99999999999999999999"} {
			p.want(c, "GET", "/api/boxes/shop/revisions?before="+bad, "", 400)
		}
	}
}

// A Box outside the limit is answered like a missing one, and its history
// is not asked for; a limit set while the page is open counts at once.
func TestHistoryLimit(t *testing.T) {
	t.Parallel()
	cluster := &historyCluster{total: 3}
	p := newPortal(t, cluster)
	missing := p.want(p.signIn("viewer"), "GET", "/api/boxes/ghost/revisions", "", 404)
	c := p.signIn("shop-viewer")
	for _, path := range []string{"billing/revisions", "billing/revisions?before=2", "billing/revisions?before=x", "ghost/revisions", "shop%2F..%2Fbilling/revisions"} {
		if got := p.want(c, "GET", "/api/boxes/"+path, "", 404); got != missing {
			t.Errorf("%s: %s", path, got)
		}
	}
	if len(cluster.got) != 0 {
		t.Errorf("asked for the history of %q", cluster.got)
	}
	p.want(c, "GET", "/api/boxes/shop/revisions", "", 200)
	p.want(p.signIn("admin"), "PUT", "/api/users/shop-viewer", `{"role":"viewer","boxes":["billing"],"disabled":false}`, 204)
	if got := p.want(c, "GET", "/api/boxes/shop/revisions", "", 404); got != missing {
		t.Errorf("taken away: %s", got)
	}
	p.want(c, "GET", "/api/boxes/billing/revisions", "", 200)
}

func TestHistoryClusterFails(t *testing.T) {
	t.Parallel()
	cluster := &historyCluster{err: &sdk.APIError{Status: 404, Code: "unknown", Message: "Not Found"}}
	p := newPortal(t, cluster)
	c := p.signIn("viewer")
	if got := p.want(c, "GET", "/api/boxes/shop/revisions", "", 502); !strings.Contains(got, "Upgrade") {
		t.Errorf("an older master: %s", got)
	}
	cluster.err = &sdk.APIError{Status: 404, Code: "not_found"}
	p.want(c, "GET", "/api/boxes/shop/revisions", "", 404) // deleted meanwhile
	cluster.err = &sdk.TransportError{Err: errors.New("dial tcp 10.1.2.3:6443: refused")}
	if got := p.want(c, "GET", "/api/boxes/shop/revisions", "", 502); !strings.Contains(got, "cluster_unreachable") || strings.Contains(got, "10.1.2.3") {
		t.Errorf("master down: %s", got)
	}
}
