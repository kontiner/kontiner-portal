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

// listCluster has the given revisions, newest first, for the Box shop.
type listCluster struct {
	historyCluster
	list []sdk.Revision
}

func (c *listCluster) ListRevisions(_ context.Context, box string, o sdk.RevisionOptions) (*sdk.RevisionPage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, box)
	p := &sdk.RevisionPage{}
	for _, v := range c.list {
		if o.Before > 0 && v.Revision >= o.Before {
			continue
		}
		if len(p.Items) == o.Limit {
			p.Next = p.Items[len(p.Items)-1].Revision
			break
		}
		p.Items = append(p.Items, v)
	}
	return p, nil
}

// numbers are the revisions of a page and its next.
func numbers(t *testing.T, body string) string {
	t.Helper()
	var h History
	if err := json.Unmarshal([]byte(body), &h); err != nil || h.Items == nil {
		t.Fatalf("%v: %s", err, body)
	}
	var out []int64
	for _, r := range h.Items {
		out = append(out, r.Revision)
	}
	return fmt.Sprint(out, h.Next)
}

func TestHistoryFilters(t *testing.T) {
	t.Parallel()
	day := func(d, hour int) time.Time { return time.Date(2026, 12, d, hour, 0, 0, 0, time.UTC) }
	cluster := &listCluster{list: []sdk.Revision{
		{Revision: 9, CreatedAt: day(28, 9), Caller: autoscaler, Phase: sdk.PhaseSucceeded},
		{Revision: 8, CreatedAt: day(28, 0), Caller: "kontiner:operators/Alice", Phase: sdk.PhaseRunning},
		{Revision: 7, CreatedAt: day(27, 12), Caller: "kontiner:operators/Alice", Phase: sdk.PhaseFailed},
		{Revision: 6, CreatedAt: day(27, 0), Caller: "kontiner:deployers/ci/main", Phase: sdk.PhaseFailed},
		{Revision: 5, CreatedAt: day(26, 23), Caller: autoscaler, Phase: sdk.PhaseFailed},
		{Revision: 4, CreatedAt: day(26, 5), Caller: "system:plugins", Phase: sdk.PhaseAborted},
		{Revision: 3, CreatedAt: day(25, 5), Caller: "kontiner:controller/refresh", Phase: sdk.PhaseSucceeded},
		{Revision: 1, CreatedAt: day(24, 5)},
	}}
	p := newPortal(t, cluster)
	c := p.signIn("shop-viewer")
	for query, want := range map[string]string{
		"":                              "[8 7 6 4 3 1] 0", // without the autoscaler's
		"autoscaler=show":               "[9 8 7 6 5 4 3 1] 0",
		"autoscaler=hide":               "[8 7 6 4 3 1] 0",
		"who=autoscaler":                "[9 5] 0",
		"who=auto":                      "[] 0",
		"who=auto&autoscaler=show":      "[9 5] 0",
		"who=ALICE":                     "[8 7] 0",
		"who=%20alice%20":               "[8 7] 0",
		"who=ci/":                       "[6] 0",
		"who=operators":                 "[] 0", // the role is not a name
		"who=kontiner":                  "[4 3] 0",
		"who=unknown":                   "[1] 0",
		"result=succeeded":              "[3] 0",
		"result=failed":                 "[7 6] 0",
		"result=aborted":                "[4] 0",
		"result=progress":               "[8] 0",
		"result=unknown":                "[1] 0",
		"result=failed&autoscaler=show": "[7 6 5] 0",
		"result=failed&who=alice":       "[7] 0",
		"result=aborted&who=alice":      "[] 0",
		"from=2026-12-27T00:00:00Z":     "[8 7 6] 0", // from is included,
		"to=2026-12-27T00:00:00Z":       "[4 3 1] 0", // and to is not
		"from=2026-12-27T00:00:00Z&to=2026-12-28T00:00:00Z":                           "[7 6] 0",
		"from=2026-12-27T00:00:00%2B07:00&to=2026-12-28T00:00:00%2B07:00":             "[7 6] 0",
		"from=2026-12-27T00:00:00%2B07:00&to=2026-12-28T00:00:00Z&autoscaler=show":    "[7 6 5] 0",
		"from=2026-12-26T00:00:00Z&to=2026-12-28T00:00:00Z&who=c&result=failed":       "[7 6] 0",
		"from=2026-12-26T00:00:00Z&to=2026-12-28T00:00:00Z&who=ci&result=failed":      "[6] 0",
		"from=2026-12-01T00:00:00Z&to=2026-12-02T00:00:00Z":                           "[] 0",
		"from=2027-01-01T00:00:00Z":                                                   "[] 0",
		"before=7&result=failed":                                                      "[6] 0",
		"before=7&result=failed&autoscaler=show&who=autoscaler&box=billing&limit=100": "[5] 0",
	} {
		if got := numbers(t, p.want(c, "GET", "/api/boxes/shop/revisions?"+query, "", 200)); got != want {
			t.Errorf("%s: %s, want %s", query, got, want)
		}
	}
	cluster.got = nil
	for _, bad := range []string{"result=x", "result=Failed", "from=yesterday", "to=2026-12-27", "from=2026-12-27T00:00:00Z&to=2026-12-27T00:00:00Z", "from=2026-12-28T00:00:00Z&to=2026-12-27T00:00:00Z"} {
		p.want(c, "GET", "/api/boxes/shop/revisions?"+bad, "", 400)
		p.want(c, "GET", "/api/boxes/billing/revisions?"+bad, "", 404) // says nothing about another Box
	}
	p.want(c, "GET", "/api/boxes/billing/revisions?autoscaler=show", "", 404)
	if len(cluster.got) != 0 {
		t.Errorf("asked for the revisions of %q", cluster.got)
	}
}

// Every match is on exactly one page, however rare they are.
func TestHistoryFilterPages(t *testing.T) {
	t.Parallel()
	for name, x := range map[string]struct {
		every, total, pages, asked int64 // one in every, or all but one in -every
	}{
		"rare":            {400, 2600, 3, 6},
		"none":            {5000, 1100, 2, 6},
		"many":            {2, 300, 3, 2},
		"a full page":     {2, 100, 1, 2},
		"one more":        {2, 102, 2, 2},
		"nothing at all":  {1, 0, 1, 1},
		"no autoscaler's": {1, 120, 3, 1},
		"nearly all":      {-10, 300, 6, 2}, // a match right after a full page
	} {
		cluster := &listCluster{}
		var want []int64
		for n := x.total; n > 0; n-- {
			v := sdk.Revision{Revision: n, Caller: autoscaler}
			if x.every > 0 && n%x.every == 0 || x.every < 0 && n%x.every != 0 {
				v.Caller = "kontiner:operators/alice"
				want = append(want, n)
			}
			cluster.list = append(cluster.list, v)
		}
		p := newPortal(t, cluster)
		c := p.signIn("viewer")
		var got []int64
		pages, path := int64(0), "/api/boxes/shop/revisions"
		for next := int64(-1); next != 0; pages++ {
			cluster.got = nil
			var h History
			if err := json.Unmarshal([]byte(p.want(c, "GET", path, "", 200)), &h); err != nil || len(h.Items) > 50 || pages > 10 {
				t.Fatalf("%s: %d items, %v", name, len(h.Items), err)
			}
			if n := int64(len(cluster.got)); n > x.asked {
				t.Errorf("%s: asked the cluster %d times", name, n)
			}
			for _, r := range h.Items {
				got = append(got, r.Revision)
			}
			next = h.Next
			path = fmt.Sprintf("/api/boxes/shop/revisions?before=%d", next)
		}
		if fmt.Sprint(got) != fmt.Sprint(want) || pages != x.pages {
			t.Errorf("%s: %d pages of %v, want %d of %v", name, pages, got, x.pages, want)
		}
	}
}
