package api

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/alerts"
	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/auth"
	"github.com/savana-id/kontiner-portal/internal/db"
)

const password = "correct horse battery"

var simulated = fakeCluster{boxes: []sdk.BoxSummary{{Name: "billing"}, {Name: "monitoring"}, {Name: "shop"}}}

// seed is a data directory with one user per case, made once because
// hashing passwords is slow on purpose. Each test gets a copy.
var seed = sync.OnceValues(func() (fs.FS, error) {
	dir, err := os.MkdirTemp("", "portal-test-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	d, err := db.Open(dir)
	if err != nil {
		return nil, err
	}
	users, err := auth.New(d, dir, nil)
	if err != nil {
		return nil, err
	}
	for _, u := range []struct {
		name       string
		role       auth.Role
		boxes      []string
		mustChange bool
	}{
		{"viewer", auth.Viewer, nil, false}, {"operator", auth.Operator, nil, false}, {"admin", auth.Admin, nil, false},
		{"shop-viewer", auth.Viewer, []string{"shop"}, false}, {"shop-operator", auth.Operator, []string{"shop", "gone"}, false},
		{"no-boxes", auth.Viewer, []string{}, false}, {"new-admin", auth.Admin, nil, true},
	} {
		if err := users.CreateUser(context.Background(), u.name, password, auth.Access{Role: u.role, Boxes: u.boxes}, u.mustChange); err != nil {
			return nil, err
		}
	}
	if err := d.Close(); err != nil { // writes everything to portal.db
		return nil, err
	}
	files := fstest.MapFS{}
	for _, name := range []string{"portal.db", "signing.key"} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		files[name] = &fstest.MapFile{Data: b, Mode: 0o600}
	}
	return files, nil
})

// portal is a server with the users of seed, over TLS because the cookies
// are Secure.
type portal struct {
	t   *testing.T
	srv *httptest.Server
	cfg Config
}

func newPortal(t *testing.T, cluster Cluster) *portal { return newPortalAt(t, cluster, nil) }

// newPortalAt is newPortal with a clock for sessions and sign-in delays.
func newPortalAt(t *testing.T, cluster Cluster, now func() time.Time) *portal {
	t.Helper()
	files, err := seed()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.CopyFS(dir, files); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	users, err := auth.New(d, dir, now)
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{Cluster: cluster, App: app, Auth: users, Log: audit.Log{DB: d}, Alerts: alerts.New(d, cluster, time.Time{}), Server: "https://10.0.0.5:9433"}
	srv := httptest.NewTLSServer(New(cfg))
	t.Cleanup(srv.Close)
	return &portal{t, srv, cfg}
}

// browser is a client with its own cookies.
func (p *portal) browser() *http.Client {
	jar, _ := cookiejar.New(nil)
	return &http.Client{Transport: p.srv.Client().Transport, Jar: jar}
}

func (p *portal) do(c *http.Client, method, path, body string, header ...string) (*http.Response, string) {
	p.t.Helper()
	req, err := http.NewRequest(method, p.srv.URL+path, strings.NewReader(body))
	if err != nil {
		p.t.Fatal(err)
	}
	for i := 0; i < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	res, err := c.Do(req)
	if err != nil {
		p.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func (p *portal) signIn(name string) *http.Client {
	p.t.Helper()
	c := p.browser()
	if res, body := p.do(c, "POST", "/api/session", `{"name":"`+name+`","password":"`+password+`"}`); res.StatusCode != 200 {
		p.t.Fatalf("sign in as %s: %d %s", name, res.StatusCode, body)
	}
	return c
}

// routeAccess is every route and who may call it. A new route must be added
// here.
var routeAccess = map[string][]string{
	"POST /api/session":         {"nobody", "new-admin", "viewer", "operator", "admin"},
	"POST /api/session/refresh": {"nobody", "new-admin", "viewer", "operator", "admin"},
	"GET /api/session":          {"new-admin", "viewer", "operator", "admin"},
	"DELETE /api/session":       {"new-admin", "viewer", "operator", "admin"},
	"POST /api/password":        {"new-admin", "viewer", "operator", "admin"},
	"GET /api/boxes":            {"viewer", "operator", "admin"},
	"GET /api/boxes/{box}":      {"viewer", "operator", "admin"},
	"GET /api/boxes/{box}/workloads/{workload}/environment":             {"viewer", "operator", "admin"},
	"POST /api/boxes/{box}/workloads/{workload}/environment":            {"operator", "admin"},
	"POST /api/boxes/{box}/workloads/{workload}/environment/reveal":     {"operator", "admin"},
	"GET /api/boxes/{box}/configs":                                      {"viewer", "operator", "admin"},
	"POST /api/boxes/{box}/configs/{config}":                            {"operator", "admin"},
	"DELETE /api/boxes/{box}/configs/{config}":                          {"operator", "admin"},
	"POST /api/boxes/{box}/configs/{config}/reveal":                     {"operator", "admin"},
	"GET /api/boxes/{box}/secrets":                                      {"viewer", "operator", "admin"},
	"GET /api/boxes/{box}/instances/{instance}":                         {"viewer", "operator", "admin"},
	"GET /api/boxes/{box}/workloads/{workload}":                         {"viewer", "operator", "admin"},
	"POST /api/boxes/{box}/workloads/{workload}/scale":                  {"operator", "admin"},
	"POST /api/boxes/{box}/workloads/{workload}/image":                  {"operator", "admin"},
	"GET /api/boxes/{box}/workloads/{workload}/limits":                  {"operator", "admin"},
	"POST /api/boxes/{box}/workloads/{workload}/limits":                 {"operator", "admin"},
	"GET /api/boxes/{box}/workloads/{workload}/room":                    {"operator", "admin"},
	"POST /api/boxes/{box}/workloads/{workload}/restart":                {"operator", "admin"},
	"DELETE /api/boxes/{box}/workloads/{workload}/instances/{instance}": {"operator", "admin"},
	"POST /api/boxes/{box}/manifest":                                    {"operator", "admin"},
	"POST /api/manifest/preview":                                        {"operator", "admin"},
	"POST /api/manifest":                                                {"operator", "admin"},
	"POST /api/boxes/{box}/delete":                                      {"admin"},
	"GET /api/boxes/{box}/delete":                                       {"admin"},
	"POST /api/boxes/{box}/rollback":                                    {"operator", "admin"},
	"GET /api/boxes/{box}/operations/{operation}":                       {"operator", "admin"},
	"POST /api/boxes/{box}/instances/{instance}/command":                {"admin"},
	"GET /api/boxes/{box}/instances/{instance}/migration":               {"admin"},
	"POST /api/boxes/{box}/instances/{instance}/migration":              {"admin"},
	"GET /api/boxes/{box}/migrations/{operation}":                       {"admin"},
	"POST /api/boxes/{box}/migrations/{operation}/abort":                {"admin"},
	"GET /api/boxes/{box}/instances/{instance}/terminal":                {"admin"},
	"GET /api/boxes/{box}/instances/{instance}/logs":                    {"viewer", "operator", "admin"},
	"GET /api/boxes/{box}/revisions":                                    {"viewer", "operator", "admin"},
	"GET /api/boxes/{box}/comparison":                                   {"viewer", "operator", "admin"},
	"GET /api/boxes/{box}/usage":                                        {"viewer", "operator", "admin"},
	"GET /api/boxes/{box}/workloads/{workload}/usage":                   {"viewer", "operator", "admin"},

	"GET /api/boxes/{box}/instances/{instance}/usage": {"viewer", "operator", "admin"},
	"GET /api/boxes/{box}/volumes/{volume}/usage":     {"viewer", "operator", "admin"},
	"GET /api/nodes":                      {"viewer", "operator", "admin"}, // see also TestNodes
	"GET /api/nodes/{node}/instances":     {"viewer", "operator", "admin"}, // see also TestInstancesOfANode
	"GET /api/nodes/{node}/usage":         {"viewer", "operator", "admin"}, // see also TestUsageOfANode
	"POST /api/nodes/join-token":          {"admin"},
	"POST /api/nodes/{node}/cordon":       {"admin"},
	"POST /api/nodes/{node}/uncordon":     {"admin"},
	"GET /api/nodes/{node}/drain":         {"admin"},
	"GET /api/nodes/{node}/drain/preview": {"admin"},
	"POST /api/nodes/{node}/drain":        {"admin"},
	"POST /api/volumes":                   {"admin"},
	"GET /api/volumes/{volume}":           {"admin"},
	"GET /api/certificate":                {"admin"},
	"GET /api/alerts":                     {"admin"},
	"PUT /api/alerts/settings":            {"admin"},
	"POST /api/alerts/test":               {"admin"},
	"GET /api/users":                      {"admin"},
	"POST /api/users":                     {"admin"},
	"PUT /api/users/{name}":               {"admin"},
	"DELETE /api/users/{name}":            {"admin"},
	"GET /api/users/{name}/missing-boxes": {"admin"},
	"POST /api/users/{name}/password":     {"admin"},
	"GET /api/activity":                   {"admin"},
}

var pathParam = regexp.MustCompile(`\{[a-z]+\}`)

func TestEveryRouteWithEveryRole(t *testing.T) {
	t.Parallel()
	p := newPortal(t, simulated)
	var patterns []string
	for _, r := range (&server{Config: p.cfg}).routes() {
		patterns = append(patterns, r.pattern)
		if _, ok := routeAccess[r.pattern]; !ok {
			t.Errorf("route %q is not in routeAccess: add it with who may call it", r.pattern)
		}
	}
	for pattern, allowed := range routeAccess {
		if !slices.Contains(patterns, pattern) {
			t.Errorf("routeAccess has %q, which is not a route", pattern)
			continue
		}
		method, path, _ := strings.Cut(pathParam.ReplaceAllString(pattern, "ghost"), " ")
		for _, who := range []string{"nobody", "new-admin", "viewer", "operator", "admin"} {
			c := p.browser()
			if who != "nobody" {
				c = p.signIn(who)
			}
			res, body := p.do(c, method, path, "")
			var e ErrorBody
			_ = json.Unmarshal([]byte(body), &e)
			refused := (e.Error.Code == "no_session" && pattern != "POST /api/session/refresh") || e.Error.Code == "forbidden" || e.Error.Code == "password_change_required"
			if refused == slices.Contains(allowed, who) {
				t.Errorf("%s as %s: %d %s, want allowed %v", pattern, who, res.StatusCode, body, !refused)
			}
			if refused && (res.StatusCode == http.StatusUnauthorized) != (who == "nobody") {
				t.Errorf("%s as %s: refused with %d", pattern, who, res.StatusCode)
			}
		}
	}
}

func TestBoxesKeepToTheUsersBoxes(t *testing.T) {
	t.Parallel()
	p := newPortal(t, simulated)
	for who, want := range map[string]string{
		"viewer": "billing monitoring shop", "operator": "billing monitoring shop", "admin": "billing monitoring shop",
		"shop-viewer": "shop", "shop-operator": "shop", "no-boxes": "",
	} {
		res, body := p.do(p.signIn(who), "GET", "/api/boxes", "")
		var list BoxList
		if err := json.Unmarshal([]byte(body), &list); err != nil || res.StatusCode != 200 || list.Items == nil {
			t.Errorf("%s: %d %s", who, res.StatusCode, body)
		}
		var names []string
		for _, b := range list.Items {
			names = append(names, b.Name)
		}
		if got := strings.Join(names, " "); got != want {
			t.Errorf("%s sees %q, want %q", who, got, want)
		}
	}
	// Without a session, nothing of the answer.
	if res, body := p.do(p.browser(), "GET", "/api/boxes", ""); res.StatusCode != 401 || strings.Contains(body, "shop") {
		t.Errorf("no session: %d %s", res.StatusCode, body)
	}
}

func TestSessionCookies(t *testing.T) {
	t.Parallel()
	p := newPortal(t, simulated)
	c := p.browser()
	res, body := p.do(c, "POST", "/api/session", `{"name":"viewer","password":"`+password+`"}`)
	if strings.TrimSpace(body) != `{"name":"viewer","role":"viewer","boxes":null,"mustChangePassword":false}` {
		t.Errorf("body %s", body)
	}
	paths := map[string]string{accessCookie: "/", refreshCookie: "/api/session"}
	for _, k := range res.Cookies() {
		if !k.HttpOnly || !k.Secure || k.SameSite != http.SameSiteStrictMode || k.Path != paths[k.Name] || k.MaxAge <= 0 || k.Domain != "" {
			t.Errorf("cookie %+v", k)
		}
		delete(paths, k.Name)
	}
	if len(paths) != 0 {
		t.Errorf("cookies missing: %v", paths)
	}
	if res, _ := p.do(c, "POST", "/api/session/refresh", ""); res.StatusCode != 200 || len(res.Cookies()) != 2 {
		t.Errorf("refresh: %d %v", res.StatusCode, res.Cookies())
	}
	if res, _ := p.do(c, "DELETE", "/api/session", ""); res.StatusCode != 204 {
		t.Errorf("sign out: %d", res.StatusCode)
	}
	for _, path := range []string{"/api/session", "/api/boxes"} {
		if res, _ := p.do(c, "GET", path, ""); res.StatusCode != 401 {
			t.Errorf("%s after sign-out: %d", path, res.StatusCode)
		}
	}
}

func TestFirstPasswordMustChange(t *testing.T) {
	t.Parallel()
	p := newPortal(t, simulated)
	c := p.signIn("new-admin")
	for body, want := range map[string]int{
		`{"current":"wrong","new":"a new long phrase"}`:                403,
		`{"current":"` + password + `","new":"short"}`:                 400,
		`{"current":"` + password + `","new":"` + password + `"}`:      400,
		`{"current":"` + password + `","new":"x","admin":"new-field"}`: 400,
	} {
		if res, got := p.do(c, "POST", "/api/password", body); res.StatusCode != want {
			t.Errorf("%s: %d %s, want %d", body, res.StatusCode, got, want)
		}
	}
	if res, body := p.do(c, "POST", "/api/password", `{"current":"`+password+`","new":"a new long phrase"}`); res.StatusCode != 200 {
		t.Fatalf("change: %d %s", res.StatusCode, body)
	}
	if res, _ := p.do(c, "GET", "/api/boxes", ""); res.StatusCode != 200 {
		t.Errorf("Boxes after the change: %d", res.StatusCode)
	}
}

func TestOtherWebsitesAreRefused(t *testing.T) {
	t.Parallel()
	p := newPortal(t, simulated)
	c := p.signIn("admin")
	for _, h := range [][]string{{"Sec-Fetch-Site", "cross-site"}, {"Sec-Fetch-Site", "same-site"}, {"Origin", "https://evil.example"}} {
		if res, body := p.do(c, "DELETE", "/api/session", "", h...); res.StatusCode != 403 {
			t.Errorf("%v: %d %s", h, res.StatusCode, body)
		}
	}
	if res, _ := p.do(c, "GET", "/api/session", ""); res.StatusCode != 200 {
		t.Errorf("the session ended: %d", res.StatusCode)
	}
}

func TestSignInDelayAnswer(t *testing.T) {
	t.Parallel()
	start := time.Now()
	p := newPortalAt(t, simulated, func() time.Time { return start }) // no time passes, however slow the hashing
	var res *http.Response
	for range 4 {
		res, _ = p.do(p.browser(), "POST", "/api/session", `{"name":"viewer","password":"wrong"}`)
	}
	if res.StatusCode != http.StatusTooManyRequests || res.Header.Get("Retry-After") == "" {
		t.Errorf("fourth attempt: %d, Retry-After %q", res.StatusCode, res.Header.Get("Retry-After"))
	}
}

func TestActivityLog(t *testing.T) {
	t.Parallel()
	p := newPortal(t, simulated)
	const typo = "my-secret-in-the-name-field"
	p.do(p.browser(), "POST", "/api/session", `{"name":"`+typo+`","password":"x"}`)
	p.do(p.browser(), "POST", "/api/session", `{"name":"viewer","password":"wrong-one"}`)
	c := p.signIn("viewer")
	p.do(c, "POST", "/api/password", `{"current":"`+password+`","new":"a new long phrase"}`)
	p.do(c, "DELETE", "/api/session", "")
	entries, err := p.cfg.Log.List(t.Context(), 10, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range slices.Backward(entries) {
		got = append(got, e.User+" "+e.Action+" "+e.Result)
		if e.Source != "127.0.0.1" || e.At.IsZero() {
			t.Errorf("entry %+v", e)
		}
	}
	want := []string{"(unknown user) sign in refused", "viewer sign in refused", "viewer sign in done", "viewer change password done", "viewer sign out done"}
	if !slices.Equal(got, want) {
		t.Errorf("log %q\nwant %q", got, want)
	}
}
