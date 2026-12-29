package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/savana-id/kontiner-portal/internal/auth"
	"github.com/savana-id/kontiner-portal/internal/prometheus"
	"github.com/savana-id/kontiner/sdk"
)

// fakeProm answers every query with body and keeps the queries.
type fakeProm struct {
	mu      sync.Mutex
	status  int
	body    string
	queries []string
}

func (f *fakeProm) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries = append(f.queries, r.FormValue("query"))
	w.WriteHeader(f.status)
	fmt.Fprint(w, strings.ReplaceAll(f.body, "END", r.FormValue("end")))
}

func (f *fakeProm) asked() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.queries
}

func (f *fakeProm) set(status int, body string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status, f.body = status, body
}

const (
	somePoints = `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"what":"cpu"},"values":[[END,"0.5"]]},{"metric":{"what":"memory missing"},"values":[[END,"1"]]}]}}`
	noPoints   = `{"status":"success","data":{"resultType":"matrix","result":[]}}`
)

// withHistory is a portal whose Prometheus is at address.
func withHistory(t *testing.T, cluster Cluster, address string) *portal {
	t.Helper()
	p := newPortal(t, cluster)
	c, err := prometheus.New(address)
	if err != nil {
		t.Fatal(err)
	}
	p.cfg.History = prometheus.Given(c)
	p.srv = httptest.NewTLSServer(New(p.cfg))
	t.Cleanup(p.srv.Close)
	return p
}

func usageOf(t *testing.T, body string) UsageHistory {
	t.Helper()
	var h UsageHistory
	if err := json.Unmarshal([]byte(body), &h); err != nil {
		t.Fatalf("%v: %s", err, body)
	}
	return h
}

func known(s UsageSeries) (n int) {
	for _, v := range s.Values {
		if v != nil {
			n++
		}
	}
	return n
}

func TestUsageHistory(t *testing.T) {
	t.Parallel()
	prom := &fakeProm{status: 200, body: somePoints}
	srv := httptest.NewServer(prom)
	defer srv.Close()
	p := withHistory(t, &detailCluster{}, srv.URL)
	const path = "/api/boxes/shop/usage"
	for _, who := range []string{"viewer", "operator", "admin", "shop-viewer", "shop-operator"} {
		h := usageOf(t, p.want(p.signIn(who), "GET", path+"?query=up&box=billing", "", 200))
		if !h.On || h.Step != 30 || len(h.CPU.Values) != 121 || len(h.Memory.Values) != 121 || time.Since(h.Start) < time.Hour || time.Since(h.Start) > time.Hour+time.Minute {
			t.Errorf("%s: %+v", who, h)
		}
		if known(h.CPU) != 1 || h.CPU.Values[120] == nil || *h.CPU.Values[120] != 0.5 || len(h.CPU.Partial) != 0 || known(h.Memory) != 0 || fmt.Sprint(h.Memory.Partial) != "[120]" {
			t.Errorf("%s: %+v", who, h)
		}
	}
	for _, q := range prom.asked() {
		if !strings.Contains(q, `box="shop"`) || strings.Contains(q, "billing") {
			t.Errorf("query %s", q)
		}
	}

	// Refused before Prometheus is asked.
	before := len(prom.asked())
	p.want(p.browser(), "GET", path, "", 401)
	p.want(p.signIn("new-admin"), "GET", path, "", 403)
	limited := p.signIn("shop-viewer")
	for _, box := range []string{"billing", "ghost", "%22%7D"} {
		if body := p.want(limited, "GET", "/api/boxes/"+box+"/usage", "", 404); !strings.Contains(body, `"not_found"`) {
			t.Errorf("%s: %s", box, body)
		}
	}
	p.want(p.signIn("no-boxes"), "GET", path, "", 404)

	// Access taken away in the middle of a session.
	p.want(limited, "GET", path, "", 200)
	if err := p.cfg.Auth.ChangeUser(t.Context(), "shop-viewer", auth.Access{Role: auth.Viewer, Boxes: []string{"billing"}}, false); err != nil {
		t.Fatal(err)
	}
	if res, body := p.do(limited, "GET", path, ""); res.StatusCode == 200 || strings.Contains(body, "0.5") {
		t.Errorf("after the change: %d %s", res.StatusCode, body)
	}
	if n := len(prom.asked()); n != before+1 {
		t.Errorf("Prometheus was asked %d times, want once", n-before)
	}
}

func TestUsageHistoryWithoutData(t *testing.T) {
	t.Parallel()
	prom := &fakeProm{status: 200, body: noPoints}
	srv := httptest.NewServer(prom)
	p := withHistory(t, &detailCluster{}, srv.URL)
	c := p.signIn("viewer")
	const path = "/api/boxes/shop/usage"
	if h := usageOf(t, p.want(c, "GET", path, "", 200)); !h.On || len(h.CPU.Values) != 121 || known(h.CPU)+known(h.Memory) != 0 {
		t.Errorf("no data: %+v", h)
	}
	down := func(what string) {
		t.Helper()
		body := p.want(c, "GET", path, "", 502)
		if !strings.Contains(body, `"history_unavailable"`) || strings.Contains(body, "10.1.2.3") || strings.Contains(body, srv.URL) {
			t.Errorf("%s: %s", what, body)
		}
		// Current usage does not need Prometheus.
		if body := p.want(c, "GET", "/api/boxes/shop", "", 200); !strings.Contains(body, `"cpu":{"used":`) {
			t.Errorf("%s, current usage: %s", what, body)
		}
	}
	prom.set(503, `{"status":"error","error":"10.1.2.3 is starting"}`)
	down("an error")
	srv.Close()
	down("stopped")
	// Prometheus is optional.
	if body := strings.TrimSpace(newOff(t, p).want(c, "GET", path, "", 200)); body != `{"on":false,"step":0,"averaged":false}` {
		t.Errorf("off: %s", body)
	}
}

// The history turns on when the Prometheus is found, without a restart.
func TestUsageHistoryIsFound(t *testing.T) {
	t.Parallel()
	prom := &fakeProm{status: 200, body: somePoints}
	srv := httptest.NewServer(prom)
	defer srv.Close()
	p := newPortal(t, newChanging())
	p.cfg.History = prometheus.Lookout(srv.URL)
	p.srv = httptest.NewTLSServer(New(p.cfg))
	defer p.srv.Close()
	c := p.signIn("admin")
	const path = "/api/boxes/shop/usage"
	if body := strings.TrimSpace(p.want(c, "GET", path, "", 200)); body != `{"on":false,"looking":true,"step":0,"averaged":false}` {
		t.Errorf("before: %s", body)
	}
	p.cfg.History.Find(t.Context(), time.Second, 5*time.Second)
	if h := usageOf(t, p.want(c, "GET", path, "", 200)); !h.On || h.Looking || len(h.CPU.Values) == 0 {
		t.Errorf("after: %+v", h)
	}
}

// newOff is p without Prometheus, with the same users and sessions.
func newOff(t *testing.T, p *portal) *portal {
	q := *p
	q.cfg.History = nil
	q.srv = httptest.NewTLSServer(New(q.cfg))
	t.Cleanup(q.srv.Close)
	return &q
}

func TestUsageRange(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 28, 4, 0, 14, 0, time.UTC)
	const day = 24 * time.Hour
	for query, want := range map[string]string{
		"":          "2026-12-28T03:00:00Z 2026-12-28T04:00:00Z 30s",
		"range=1h":  "2026-12-28T03:00:00Z 2026-12-28T04:00:00Z 30s",
		"range=6h":  "2026-12-27T22:00:00Z 2026-12-28T04:00:00Z 2m0s",
		"range=24h": "2026-12-27T04:00:00Z 2026-12-28T04:00:00Z 10m0s",
		"range=7d":  "2026-12-21T04:00:00Z 2026-12-28T04:00:00Z 1h0m0s",
		// Exactly 15 days, up to now and earlier, and in another time zone.
		"from=2026-12-13T04:00:00Z&to=2026-12-28T04:00:00Z":          "2026-12-13T04:00:00Z 2026-12-28T04:00:00Z 2h0m0s",
		"from=2026-12-13T11:00:00%2B07:00&to=2026-12-28T04:00:00Z":   "2026-12-13T04:00:00Z 2026-12-28T04:00:00Z 2h0m0s",
		"from=2026-12-28T03:00:00Z&to=2026-12-28T03:01:00Z":          "2026-12-28T03:00:00Z 2026-12-28T03:01:00Z 30s",
		"from=2026-12-28T03:00:00Z&to=2026-12-28T04:01:14Z":          "2026-12-28T03:00:00Z 2026-12-28T04:01:00Z 30s",
		"from=2026-12-13T03:59:59Z&to=2026-12-28T04:00:00Z":          "at most 15 days",
		"from=0001-01-01T00:00:00Z&to=2026-12-28T04:00:00Z":          "at most 15 days",
		"from=2026-12-28T04:00:00Z&to=2026-12-28T03:00:00Z":          "before the end",
		"from=2026-12-28T03:00:00Z&to=2026-12-28T03:00:00Z":          "before the end",
		"from=2026-12-28T03:00:00Z&to=2026-12-28T04:01:15Z":          "in the future",
		"from=2026-12-28T03:00:00Z":                                  "a start and an end",
		"to=2026-12-28T03:00:00Z":                                    "a start and an end",
		"from=&to=":                                                  "a start and an end",
		"from=yesterday&to=2026-12-28T03:00:00Z":                     "a start and an end",
		"range=1h&from=2026-12-28T03:00:00Z&to=2026-12-28T04:00:00Z": "not both",
		"range=15d": "must be 1h", "range=": "must be 1h", "range=1h%5B1y%5D": "must be 1h",
	} {
		q, err := url.ParseQuery(query)
		if err != nil {
			t.Fatal(err)
		}
		r, problem := usageRange(q, now)
		if problem != "" {
			if strings.HasPrefix(want, "2026") || !strings.Contains(problem, want) {
				t.Errorf("%q: %q, want %q", query, problem, want)
			}
			continue
		}
		if got := r.Start.Format(time.RFC3339) + " " + r.End.Format(time.RFC3339) + " " + r.Step.String(); got != want || r.End.Sub(r.Start) > 15*day {
			t.Errorf("%q: %s, want %s", query, got, want)
		}
	}
}

func TestUsageRangeOverHTTP(t *testing.T) {
	t.Parallel()
	prom := &fakeProm{status: 200, body: somePoints}
	srv := httptest.NewServer(prom)
	defer srv.Close()
	p := withHistory(t, &detailCluster{}, srv.URL)
	c := p.signIn("shop-viewer")
	now := time.Now() // read once: a second more would be over 15 days
	at := func(ago time.Duration) string { return now.Add(-ago).UTC().Format(time.RFC3339) }
	const day = 24 * time.Hour
	good := []string{"range=1h", "range=6h", "range=24h", "range=7d", "from=" + at(15*day) + "&to=" + at(0)}
	for i, steps := range []int{120, 180, 144, 168, 180} {
		h := usageOf(t, p.want(c, "GET", "/api/boxes/shop/usage?"+good[i], "", 200))
		if len(h.CPU.Values) != steps+1 && len(h.CPU.Values) != steps || h.Averaged != (i > 0) || known(h.CPU) != 1 {
			t.Errorf("%s: %d values, averaged %v", good[i], len(h.CPU.Values), h.Averaged)
		}
	}
	asked := len(prom.asked())
	// A bad range never reaches Prometheus, and another Box stays hidden
	// whatever the range.
	for _, bad := range []string{"from=" + at(15*day+time.Minute) + "&to=" + at(0), "from=" + at(0) + "&to=" + at(time.Hour), "range=1y"} {
		if body := p.want(c, "GET", "/api/boxes/shop/usage?"+bad, "", 400); !strings.Contains(body, `"invalid"`) {
			t.Errorf("%s: %s", bad, body)
		}
		p.want(c, "GET", "/api/boxes/billing/usage?"+bad, "", 404)
	}
	for _, q := range good {
		p.want(c, "GET", "/api/boxes/billing/usage?"+q, "", 404)
		p.want(p.browser(), "GET", "/api/boxes/shop/usage?"+q, "", 401)
	}
	if n := len(prom.asked()); n != asked {
		t.Errorf("Prometheus was asked %d times more", n-asked)
	}
}

// twoWebs has a workload web in both shop and billing.
type twoWebs struct{ detailCluster }

func (c *twoWebs) GetBox(ctx context.Context, name string) (*sdk.Box, error) {
	b, err := c.detailCluster.GetBox(ctx, name)
	if name == "billing" {
		b.Workloads = []sdk.Workload{{Box: name, Name: "web"}, {Box: name, Name: "ledger"}}
	}
	return b, err
}

func TestUsageOfAWorkload(t *testing.T) {
	t.Parallel()
	prom := &fakeProm{status: 200, body: somePoints}
	srv := httptest.NewServer(prom)
	defer srv.Close()
	p := withHistory(t, &twoWebs{}, srv.URL)
	const web = "/api/boxes/shop/workloads/web/usage"

	// Two workloads of the same name are told apart by their Box.
	for path, of := range map[string]string{web + "?range=7d&workload=off&box=billing": `box="shop",workload="web"`, "/api/boxes/billing/workloads/web/usage": `box="billing",workload="web"`} {
		before := len(prom.asked())
		if h := usageOf(t, p.want(p.signIn("viewer"), "GET", path, "", 200)); !h.On || known(h.CPU) != 1 {
			t.Errorf("%s: %+v", path, h)
		}
		asked := prom.asked()[before:]
		if len(asked) != 1 {
			t.Fatalf("%s: %d queries", path, len(asked))
		}
		if box := of[:strings.Index(of, ",")]; !strings.Contains(asked[0], of) || strings.Count(asked[0], "box=") != strings.Count(asked[0], box) || strings.Contains(asked[0], `"off"`) {
			t.Errorf("%s asked %s", path, asked[0])
		}
	}

	// Refused before Prometheus is asked.
	before := len(prom.asked())
	limited := p.signIn("shop-viewer")
	p.want(p.browser(), "GET", web, "", 401)
	p.want(p.signIn("no-boxes"), "GET", web, "", 404)
	for _, bad := range []string{"", "?range=7d", "?range=1y"} {
		// billing has a web too, which this user may not learn.
		other, none := p.want(limited, "GET", "/api/boxes/billing/workloads/web/usage"+bad, "", 404), p.want(limited, "GET", "/api/boxes/ghost/workloads/web/usage"+bad, "", 404)
		if other != none {
			t.Errorf("another Box answers %s, one that does not exist %s", other, none)
		}
	}
	for _, name := range []string{"ledger", "ghost", "clean", "%22%7D", "%2A"} { // of another Box, unknown, a CronJob
		if body := p.want(limited, "GET", "/api/boxes/shop/workloads/"+name+"/usage", "", 404); !strings.Contains(body, "no such workload") {
			t.Errorf("%s: %s", name, body)
		}
	}
	for _, bad := range []string{"range=1y", "from=2026-12-01T00:00:00Z&to=2026-12-16T00:00:01Z", "from=2026-12-02T00:00:00Z&to=2026-12-01T00:00:00Z"} {
		p.want(limited, "GET", web+"?"+bad, "", 400)
	}
	if n := len(prom.asked()); n != before {
		t.Errorf("Prometheus was asked %d times", n-before)
	}

	// No data, and access taken away in the middle of a session.
	prom.set(200, noPoints)
	if h := usageOf(t, p.want(limited, "GET", web, "", 200)); !h.On || len(h.CPU.Values) != 121 || known(h.CPU)+known(h.Memory) != 0 {
		t.Errorf("no data: %+v", h)
	}
	prom.set(200, somePoints)
	before = len(prom.asked())
	if err := p.cfg.Auth.ChangeUser(t.Context(), "shop-viewer", auth.Access{Role: auth.Viewer, Boxes: []string{"billing"}}, false); err != nil {
		t.Fatal(err)
	}
	if res, body := p.do(limited, "GET", web, ""); res.StatusCode == 200 || strings.Contains(body, "0.5") {
		t.Errorf("after the change: %d %s", res.StatusCode, body)
	}
	if n := len(prom.asked()); n != before {
		t.Error("Prometheus was asked after the change")
	}

	// Without Prometheus, current usage still loads.
	c := p.signIn("viewer")
	srv.Close()
	if body := p.want(c, "GET", web, "", 502); !strings.Contains(body, `"history_unavailable"`) || strings.Contains(body, srv.URL) {
		t.Errorf("down: %s", body)
	}
	if body := p.want(c, "GET", "/api/boxes/shop/workloads/web", "", 200); !strings.Contains(body, `"cpu":{"used":`) {
		t.Errorf("current usage: %s", body)
	}
	if h := usageOf(t, newOff(t, p).want(c, "GET", web, "", 200)); h.On {
		t.Error("on without Prometheus")
	}
}

// twoInstances also has an instance in billing, and a CronJob run in shop.
type twoInstances struct{ detailCluster }

func (c *twoInstances) GetBox(ctx context.Context, name string) (*sdk.Box, error) {
	b, err := c.detailCluster.GetBox(ctx, name)
	switch name {
	case "billing":
		b.Instances = []sdk.Instance{{ID: "ledger-1", Node: "w1", Phase: "Ready"}}
	case "shop":
		b.Instances = append(b.Instances, sdk.Instance{ID: "clean-1", Node: "w1", Phase: "Running"})
	}
	return b, err
}

func TestUsageOfAnInstance(t *testing.T) {
	t.Parallel()
	prom := &fakeProm{status: 200, body: somePoints}
	srv := httptest.NewServer(prom)
	defer srv.Close()
	p := withHistory(t, &twoInstances{}, srv.URL)
	usage := func(box, id string) string { return "/api/boxes/" + box + "/instances/" + id + "/usage" }

	for _, x := range []struct{ who, box, id, query string }{
		{"viewer", "shop", "a", "?range=7d&instance=ledger-1&box=billing"}, {"shop-viewer", "shop", "a", ""}, {"shop-operator", "shop", "clean-1", "?range=6h"},
		{"admin", "billing", "ledger-1", ""},
	} {
		before := len(prom.asked())
		if h := usageOf(t, p.want(p.signIn(x.who), "GET", usage(x.box, x.id)+x.query, "", 200)); !h.On || known(h.CPU) != 1 {
			t.Errorf("%+v: %+v", x, h)
		}
		asked := prom.asked()[before:]
		if len(asked) != 1 {
			t.Fatalf("%+v: %d queries", x, len(asked))
		}
		of := fmt.Sprintf("box=%q,instance_id=%q", x.box, x.id)
		if n := strings.Count(asked[0], of); n == 0 || n != strings.Count(asked[0], "box=") || n != strings.Count(asked[0], "instance_id=") {
			t.Errorf("%+v asked %s", x, asked[0])
		}
	}

	// Refused before Prometheus is asked.
	before := len(prom.asked())
	limited := p.signIn("shop-viewer")
	p.want(p.browser(), "GET", usage("shop", "a"), "", 401)
	p.want(p.signIn("no-boxes"), "GET", usage("shop", "a"), "", 404)
	for _, bad := range []string{"", "?range=7d", "?range=1y"} {
		// ledger-1 is real, which this user may not learn.
		other, none := p.want(limited, "GET", usage("billing", "ledger-1")+bad, "", 404), p.want(limited, "GET", usage("ghost", "ledger-1")+bad, "", 404)
		if other != none {
			t.Errorf("another Box answers %s, one that does not exist %s", other, none)
		}
		// Nor through a Box that they may see, nor may an admin.
		through, unknown := p.want(limited, "GET", usage("shop", "ledger-1")+bad, "", 404), p.want(limited, "GET", usage("shop", "ghost-1")+bad, "", 404)
		if through != unknown || !strings.Contains(through, "no such instance") {
			t.Errorf("an instance of another Box answers %s, one that does not exist %s", through, unknown)
		}
	}
	p.want(p.signIn("admin"), "GET", usage("shop", "ledger-1"), "", 404)
	for _, id := range []string{"%22%7D", "%2A", ".%2B", "A"} {
		p.want(limited, "GET", usage("shop", id), "", 404)
	}
	for _, bad := range []string{"range=1y", "from=2026-12-01T00:00:00Z&to=2026-12-16T00:00:01Z", "from=2026-12-02T00:00:00Z&to=2026-12-01T00:00:00Z"} {
		p.want(limited, "GET", usage("shop", "a")+"?"+bad, "", 400)
	}
	if n := len(prom.asked()); n != before {
		t.Errorf("Prometheus was asked %d times", n-before)
	}

	// No data, and access taken away in the middle of a session.
	prom.set(200, noPoints)
	if h := usageOf(t, p.want(limited, "GET", usage("shop", "a"), "", 200)); !h.On || len(h.CPU.Values) != 121 || known(h.CPU)+known(h.Memory) != 0 {
		t.Errorf("no data: %+v", h)
	}
	prom.set(200, somePoints)
	before = len(prom.asked())
	if err := p.cfg.Auth.ChangeUser(t.Context(), "shop-viewer", auth.Access{Role: auth.Viewer, Boxes: []string{"billing"}}, false); err != nil {
		t.Fatal(err)
	}
	if res, body := p.do(limited, "GET", usage("shop", "a"), ""); res.StatusCode == 200 || strings.Contains(body, "0.5") {
		t.Errorf("after the change: %d %s", res.StatusCode, body)
	}
	if n := len(prom.asked()); n != before {
		t.Error("Prometheus was asked after the change")
	}

	c := p.signIn("viewer")
	srv.Close()
	if body := p.want(c, "GET", usage("shop", "a"), "", 502); !strings.Contains(body, `"history_unavailable"`) || strings.Contains(body, srv.URL) {
		t.Errorf("down: %s", body)
	}
	if h := usageOf(t, newOff(t, p).want(c, "GET", usage("shop", "a"), "", 200)); h.On {
		t.Error("on without Prometheus")
	}
}

func TestUsageOfANode(t *testing.T) {
	t.Parallel()
	prom := &fakeProm{status: 200, body: somePoints}
	srv := httptest.NewServer(prom)
	defer srv.Close()
	p := withHistory(t, fakeCluster{nodes: []sdk.Node{{Name: "w1"}, {Name: "w2"}}}, srv.URL)
	const path = "/api/nodes/w1/usage"
	c := p.signIn("viewer")
	for i, query := range []string{"", "?range=7d&node=w2", "?range=6h"} {
		if h := usageOf(t, p.want(c, "GET", path+query, "", 200)); !h.On || known(h.CPU) != 1 {
			t.Errorf("%s: %+v", query, h)
		}
		if asked := prom.asked(); len(asked) != i+1 || !strings.Contains(asked[i], `worker="w1"`) || strings.Contains(asked[i], "w2") {
			t.Errorf("%s asked %v", query, asked)
		}
	}

	// Refused before Prometheus is asked. A user with a limit learns nothing
	// about any node, not even whether it exists.
	before := len(prom.asked())
	p.want(p.browser(), "GET", path, "", 401)
	for _, who := range []string{"shop-viewer", "shop-operator", "no-boxes"} {
		limited := p.signIn(who)
		for _, query := range []string{"", "?range=7d", "?range=1y"} {
			if real, none := p.want(limited, "GET", path+query, "", 403), p.want(limited, "GET", "/api/nodes/ghost/usage"+query, "", 403); real != none {
				t.Errorf("%s: %s and %s", who, real, none)
			}
		}
	}
	for _, name := range []string{"ghost", "W1", "%22%7D", ".%2B"} {
		p.want(c, "GET", "/api/nodes/"+name+"/usage", "", 404)
	}
	for _, bad := range []string{"range=1y", "from=2026-12-01T00:00:00Z&to=2026-12-16T00:00:01Z", "from=2026-12-02T00:00:00Z&to=2026-12-01T00:00:00Z"} {
		p.want(c, "GET", path+"?"+bad, "", 400)
	}
	// Limited to some Boxes in the middle of a session.
	if err := p.cfg.Auth.ChangeUser(t.Context(), "viewer", auth.Access{Role: auth.Viewer, Boxes: []string{"shop"}}, false); err != nil {
		t.Fatal(err)
	}
	if res, body := p.do(c, "GET", path, ""); res.StatusCode == 200 || strings.Contains(body, "0.5") {
		t.Errorf("after the change: %d %s", res.StatusCode, body)
	}
	if n := len(prom.asked()); n != before {
		t.Errorf("Prometheus was asked %d times", n-before)
	}

	c = p.signIn("operator")
	prom.set(200, noPoints)
	if h := usageOf(t, p.want(c, "GET", path, "", 200)); !h.On || len(h.CPU.Values) != 121 || known(h.CPU)+known(h.Memory) != 0 {
		t.Errorf("no data: %+v", h)
	}
	srv.Close()
	if body := p.want(c, "GET", path, "", 502); !strings.Contains(body, `"history_unavailable"`) || strings.Contains(body, srv.URL) {
		t.Errorf("down: %s", body)
	}
	p.want(c, "GET", "/api/nodes", "", 200)
	if h := usageOf(t, newOff(t, p).want(c, "GET", path, "", 200)); h.On {
		t.Error("on without Prometheus")
	}
}

func TestDiskOfANode(t *testing.T) {
	t.Parallel()
	prom := &fakeProm{status: 200, body: `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"what":"disk"},"values":[[END,"0"]]}]}}`}
	srv := httptest.NewServer(prom)
	defer srv.Close()
	p := withHistory(t, fakeCluster{nodes: []sdk.Node{{Name: "w1"}}}, srv.URL)
	h := usageOf(t, p.want(p.signIn("viewer"), "GET", "/api/nodes/w1/usage", "", 200))
	if len(h.Disk.Values) != 121 || known(h.Disk) != 1 || *h.Disk.Values[120] != 0 { // measured, and empty
		t.Errorf("%+v", h.Disk)
	}
	if body := p.want(p.signIn("shop-viewer"), "GET", "/api/nodes/w1/usage", "", 403); strings.Contains(body, "disk") {
		t.Error(body)
	}
}

// movedVolumes has volumes in every place that one can be.
type movedVolumes struct{ detailCluster }

func (c *movedVolumes) ListVolumes(context.Context) ([]sdk.Volume, error) {
	return []sdk.Volume{
		{Name: "loose", Nodes: []string{"w1"}},
		{Name: "theirs", Box: "secret", Nodes: []string{"w1"}},
		{Name: "bills", Box: "billing", Nodes: []string{"w1"}},
		{Name: "data", Box: "shop", Nodes: []string{"w1"}},
		{Name: "moved", Box: "shop", Nodes: []string{"w1", "w2"}, Owner: "w2"},
		{Name: "unclear", Box: "shop", Nodes: []string{"w1", "w2"}},
		{Name: "missing", Box: "shop"},
	}, c.volumesErr
}

func TestUsageOfAVolume(t *testing.T) {
	t.Parallel()
	const body = `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"what":"disk"},"values":[[END,"0"]]}]}}`
	prom := &fakeProm{status: 200, body: body}
	srv := httptest.NewServer(prom)
	defer srv.Close()
	cluster := &movedVolumes{}
	p := withHistory(t, cluster, srv.URL)
	const path = "/api/boxes/shop/volumes/data/usage"
	for i, who := range []string{"viewer", "operator", "admin", "shop-viewer", "shop-operator"} {
		answer := p.want(p.signIn(who), "GET", path+"?volume=bills", "", 200)
		h := usageOf(t, answer)
		if len(h.Disk.Values) != 121 || known(h.Disk) != 1 || *h.Disk.Values[120] != 0 || strings.Contains(answer, `"cpu"`) || strings.Contains(answer, `"memory"`) {
			t.Errorf("%s: %s", who, answer)
		}
		if asked := prom.asked(); len(asked) != i+1 || !strings.Contains(asked[i], `worker="w1",volume="data"`) || strings.Contains(asked[i], "bills") {
			t.Errorf("%s asked %v", who, asked)
		}
	}

	// The copy that is the volume, as in current usage.
	c := p.signIn("shop-viewer")
	for name, node := range map[string]string{"moved": "w2", "unclear": "", "missing": ""} {
		p.want(c, "GET", "/api/boxes/shop/volumes/"+name+"/usage", "", 200)
		if asked := prom.asked(); !strings.Contains(asked[len(asked)-1], `worker="`+node+`",volume="`+name+`"`) {
			t.Errorf("%s: %s", name, asked[len(asked)-1])
		}
	}

	// Refused before Prometheus is asked, without a word about other Boxes.
	before := len(prom.asked())
	p.want(p.browser(), "GET", path, "", 401)
	none := p.want(c, "GET", "/api/boxes/shop/volumes/ghost/usage", "", 404)
	for _, name := range []string{"theirs", "bills", "loose", "DATA", "%22%7D"} {
		if got := p.want(c, "GET", "/api/boxes/shop/volumes/"+name+"/usage", "", 404); got != none {
			t.Errorf("%s: %s", name, got)
		}
	}
	noBox := p.want(c, "GET", "/api/boxes/ghost/volumes/bills/usage", "", 404)
	for _, query := range []string{"", "?range=7d", "?range=1y"} {
		if got := p.want(c, "GET", "/api/boxes/billing/volumes/bills/usage"+query, "", 404); got != noBox {
			t.Errorf("another Box: %s", got)
		}
	}
	p.want(c, "GET", path+"?range=1y", "", 400)
	if err := p.cfg.Auth.ChangeUser(t.Context(), "shop-viewer", auth.Access{Role: auth.Viewer, Boxes: []string{"billing"}}, false); err != nil {
		t.Fatal(err)
	}
	if res, got := p.do(c, "GET", path, ""); res.StatusCode == 200 {
		t.Errorf("after the change: %s", got)
	}
	if n := len(prom.asked()); n != before {
		t.Errorf("Prometheus was asked %d times", n-before)
	}

	c = p.signIn("viewer")
	prom.set(200, noPoints)
	if h := usageOf(t, p.want(c, "GET", path, "", 200)); !h.On || len(h.Disk.Values) != 121 || known(h.Disk) != 0 {
		t.Errorf("no data: %+v", h)
	}
	srv.Close()
	if got := p.want(c, "GET", path, "", 502); !strings.Contains(got, `"history_unavailable"`) {
		t.Errorf("down: %s", got)
	}
	if h := usageOf(t, newOff(t, p).want(c, "GET", path, "", 200)); h.On {
		t.Error("on without Prometheus")
	}
	cluster.volumesErr = &sdk.TransportError{Err: context.DeadlineExceeded}
	if res, got := p.do(c, "GET", path, ""); res.StatusCode < 500 || strings.Contains(got, "history") {
		t.Errorf("cluster down: %d %s", res.StatusCode, got)
	}
}
