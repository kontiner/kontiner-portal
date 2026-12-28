package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/savana-id/kontiner-portal/internal/auth"
	"github.com/savana-id/kontiner-portal/internal/prometheus"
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
	var err error
	if p.cfg.History, err = prometheus.New(address); err != nil {
		t.Fatal(err)
	}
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
	if body := strings.TrimSpace(newOff(t, p).want(c, "GET", path, "", 200)); body != `{"on":false,"step":0,"cpu":{"values":[],"partial":[]},"memory":{"values":[],"partial":[]}}` {
		t.Errorf("off: %s", body)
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
