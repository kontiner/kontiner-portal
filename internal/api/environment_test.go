package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

const hidden = "dummy-Passw0rd"

type envCluster struct {
	*changingCluster
	patches []string
}

func newEnv() *envCluster { return &envCluster{changingCluster: newChanging()} }

func (c *envCluster) GetBox(ctx context.Context, name string) (*sdk.Box, error) {
	b, err := c.changingCluster.GetBox(ctx, name)
	if err == nil {
		b.Workloads[0].Env = []sdk.EnvVar{{Name: "Z_FIRST", Value: "1"}, {Name: "DB_PASSWORD", Value: hidden}, {Name: "EMPTY"}}
		b.Workloads = append(b.Workloads, sdk.Workload{Name: "plain"}, sdk.Workload{Name: "agent", Plugin: "vault"})
	}
	return b, err
}

func (c *envCluster) PatchWorkload(ctx context.Context, box, workload string, patch any, o sdk.PatchOptions) (*sdk.Result, error) {
	raw, _ := json.Marshal(patch)
	c.set(func() { c.patches = append(c.patches, string(raw)) })
	return c.changingCluster.SetImage(ctx, box, workload, "env", o) // the same from here
}

const envWeb = "/api/boxes/shop/workloads/web/environment"

// envLog is what the activity log says about environments, oldest first. No
// entry of any kind may have the hidden value.
func envLog(t *testing.T, p *portal) []string {
	t.Helper()
	entries, err := p.cfg.Log.List(t.Context(), 100, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range slices.Backward(entries) {
		if strings.Contains(fmt.Sprint(e), hidden) {
			t.Errorf("the log has the value: %+v", e)
		}
		if strings.HasSuffix(e.Action, "environment") {
			out = append(out, e.User+" "+e.Action+" "+e.Target+" "+e.Result)
		}
	}
	return out
}

func TestEnvironmentWithoutValues(t *testing.T) {
	t.Parallel()
	p := newPortal(t, newEnv())
	for _, who := range []string{"viewer", "operator", "admin", "shop-viewer"} {
		c := p.signIn(who)
		if got := strings.TrimSpace(p.want(c, "GET", envWeb, "", 200)); got != `{"revision":4,"names":["Z_FIRST","DB_PASSWORD","EMPTY"]}` {
			t.Errorf("%s: %s", who, got)
		}
		for _, path := range []string{"/api/boxes/shop", "/api/boxes/shop/workloads/web"} {
			if got := p.want(c, "GET", path, "", 200); strings.Contains(got, hidden) || strings.Contains(got, "DB_PASSWORD") {
				t.Errorf("%s, %s: %s", who, path, got)
			}
		}
	}
	if got := p.want(p.signIn("viewer"), "GET", "/api/boxes/shop/workloads/plain/environment", "", 200); !strings.Contains(got, `"names":[]`) {
		t.Error(got)
	}
	p.want(p.signIn("shop-viewer"), "GET", "/api/boxes/billing/workloads/web/environment", "", 404)
}

func TestReveal(t *testing.T) {
	t.Parallel()
	p := newPortal(t, newEnv())
	const body = `{"name":"DB_PASSWORD"}`
	for _, who := range []string{"operator", "shop-operator"} {
		res, got := p.do(p.signIn(who), "POST", envWeb+"/reveal", body)
		if res.StatusCode != 200 || strings.TrimSpace(got) != `{"value":"`+hidden+`"}` || res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %s %v", who, res.StatusCode, got, res.Header)
		}
	}
	for _, x := range []struct {
		who, path, body string
		status          int
	}{
		{"viewer", "shop/workloads/web", body, 403}, {"shop-viewer", "shop/workloads/web", body, 403}, {"new-admin", "shop/workloads/web", body, 403},
		{"shop-operator", "billing/workloads/web", body, 404}, {"operator", "ghost/workloads/web", body, 404}, {"operator", "shop/workloads/ghost", body, 404},
		{"operator", "portal/workloads/web", body, 403},
		{"operator", "shop/workloads/plain", body, 404}, {"operator", "shop/workloads/web", `{"name":"GONE"}`, 404},
		{"operator", "shop/workloads/web", `{}`, 400}, {"operator", "shop/workloads/web", `{"name":"a b"}`, 400}, {"operator", "shop/workloads/web", ``, 400},
	} {
		if got := p.want(p.signIn(x.who), "POST", "/api/boxes/"+x.path+"/environment/reveal", x.body, x.status); strings.Contains(got, hidden) {
			t.Errorf("%+v: %s", x, got)
		}
	}
	p.want(p.browser(), "POST", envWeb+"/reveal", body, 401)
	p.want(p.signIn("admin"), "POST", "/api/boxes/portal/workloads/web/environment/reveal", body, 200)
	want := []string{"operator show environment shop/web shown: DB_PASSWORD", "shop-operator show environment shop/web shown: DB_PASSWORD",
		"operator show environment portal/web refused: DB_PASSWORD: the portal's own Box", "admin show environment portal/web shown: DB_PASSWORD"}
	if got := envLog(t, p); !slices.Equal(got, want) {
		t.Errorf("log %q, want %q", got, want)
	}
}

func TestSetEnvironment(t *testing.T) {
	t.Parallel()
	for _, x := range []struct{ body, patch, log string }{
		{`"set":{"B_NEW":"two\nlines","A_NEW":""}`, `{"env":[{"name":"Z_FIRST","value":"1"},{"name":"DB_PASSWORD","value":"dummy-Passw0rd"},{"name":"EMPTY","value":""},{"name":"A_NEW","value":""},{"name":"B_NEW","value":"two\nlines"}]}`, "added A_NEW, B_NEW"},
		{`"set":{"DB_PASSWORD":""}`, `{"env":[{"name":"Z_FIRST","value":"1"},{"name":"DB_PASSWORD","value":""},{"name":"EMPTY","value":""}]}`, "changed DB_PASSWORD"},
		{`"set":{"NEW":"x","EMPTY":"y"},"remove":["Z_FIRST"]`, `{"env":[{"name":"DB_PASSWORD","value":"dummy-Passw0rd"},{"name":"EMPTY","value":"y"},{"name":"NEW","value":"x"}]}`, "added NEW; changed EMPTY; removed Z_FIRST"},
		{`"remove":["Z_FIRST","EMPTY","DB_PASSWORD"]`, `{"env":null}`, "removed DB_PASSWORD, EMPTY, Z_FIRST"},
	} {
		for phase, result := range map[string]string{sdk.PhaseSucceeded: "succeeded", sdk.PhaseFailed: "failed"} {
			cluster := newEnv()
			p := newPortal(t, cluster)
			go Follow(t.Context(), cluster, p.cfg.Log, 5*time.Millisecond)
			if got := strings.TrimSpace(p.want(p.signIn("shop-operator"), "POST", envWeb, `{`+x.body+`,"revision":4}`, 202)); got != `{"operation":"op-5"}` {
				t.Error(got)
			}
			if !slices.Equal(cluster.patches, []string{x.patch}) || !slices.Equal(cluster.calls, []string{"shop/web env if 4"}) {
				t.Errorf("the master got %q %q\nwant %q", cluster.patches, cluster.calls, x.patch)
			}
			cluster.set(func() { cluster.operations["op-5"].Phase = phase })
			start := "shop-operator change environment shop/web "
			want := []string{start + "started: " + x.log, start + result + ": " + x.log}
			for range 200 {
				if slices.Equal(envLog(t, p), want) {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if got := envLog(t, p); !slices.Equal(got, want) {
				t.Errorf("log %q, want %q", got, want)
			}
		}
	}
}

func TestSetEnvironmentRefused(t *testing.T) {
	t.Parallel()
	cluster := newEnv()
	p := newPortal(t, cluster)
	c := p.signIn("operator")
	many := map[string]string{}
	for i := range maxEnv - 2 { // with the three there, one too many
		many[fmt.Sprintf("N%d", i)] = hidden
	}
	raw, _ := json.Marshal(many)
	for _, body := range []string{``, `{}`, `{"revision":4}`, `{"set":{"A":"x"}}`, `{"set":{"A":"x"},"revision":0}`, `{"set":{"A":"x"},"revision":4,"env":[]}`,
		`{"set":{"1A":"` + hidden + `"},"revision":4}`, `{"set":{"A B":"x"},"revision":4}`, `{"set":{"":"x"},"revision":4}`, `{"set":{"` + strings.Repeat("A", 257) + `":"x"},"revision":4}`,
		`{"set":{"A":"` + hidden + `\u0000"},"revision":4}`, `{"remove":["GONE"],"revision":4}`, `{"remove":["EMPTY","EMPTY"],"revision":4}`,
		`{"set":{"EMPTY":"x"},"remove":["EMPTY"],"revision":4}`, `{"set":` + string(raw) + `,"revision":4}`, `{"set":{"A":"` + strings.Repeat("x", maxEnvBytes-30) + `"},"revision":4}`, `{"set":{"A":"` + strings.Repeat("x", maxBody) + `"},"revision":4}`,
	} {
		if got := p.want(c, "POST", envWeb, body, 400); strings.Contains(got, hidden) {
			t.Error(got)
		}
	}
	const body = `{"set":{"A":"x"},"revision":4}`
	for _, x := range []struct {
		who, path string
		status    int
	}{
		{"viewer", "shop/workloads/web", 403}, {"shop-viewer", "shop/workloads/web", 403}, {"shop-operator", "billing/workloads/web", 404},
		{"operator", "shop/workloads/ghost", 404}, {"operator", "portal/workloads/web", 403}, {"admin", "plugin-vault/workloads/web", 403}, {"admin", "shop/workloads/agent", 403},
	} {
		p.want(p.signIn(x.who), "POST", "/api/boxes/"+x.path+"/environment", body, x.status)
	}
	// Also when the variable to remove is gone in the newer revision.
	for _, body := range []string{`{"set":{"A":"x"},"revision":3}`, `{"remove":["GONE"],"revision":3}`} {
		if got := code(t, p.want(c, "POST", envWeb, body, 409)); got != "box_changed" {
			t.Error(got)
		}
	}
	if len(cluster.patches) != 0 {
		t.Errorf("the master got %q", cluster.patches)
	}
	cluster.set(func() { cluster.race = func() { cluster.revision = 5 } }) // faster by a moment
	if got := code(t, p.want(c, "POST", envWeb, body, 409)); got != "box_changed" {
		t.Error(got)
	}
	// As a master refuses it whose SDK answer has no plugin; "v" is in its words.
	cluster.set(func() {
		cluster.race = nil
		cluster.scaleErr = &sdk.APIError{Status: 400, Code: "invalid", Message: "workload web is the agent of plugin vault, which manages it"}
	})
	if got := code(t, p.want(c, "POST", envWeb, `{"set":{"A":"v"},"revision":5}`, 403)); got != "plugin_managed" {
		t.Error(got)
	}
	envLog(t, p)
}

type lines struct {
	mu sync.Mutex
	bytes.Buffer
}

func (l *lines) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.Buffer.Write(b)
}

// Not parallel: it reads the portal's own log. A master that repeats a value
// in its errors does not get it to the user or to a log.
func TestEnvironmentErrorsWithoutValues(t *testing.T) {
	var out lines
	before := log.Writer()
	log.SetOutput(&out)
	defer log.SetOutput(before)
	for _, err := range []error{
		&sdk.APIError{Status: 400, Code: "invalid", Message: "bad env", Problems: []string{"env A: " + hidden + " is not allowed"}},
		&sdk.APIError{Status: 400, Code: "invalid", Message: "bad value " + hidden},
		&sdk.APIError{Status: 500, Code: "internal", Message: hidden},
		&sdk.TransportError{Err: errors.New("timeout")},
	} {
		cluster := newEnv()
		cluster.scaleErr = err
		p := newPortal(t, cluster)
		res, body := p.do(p.signIn("operator"), "POST", envWeb, `{"set":{"A":"`+hidden+`"},"revision":4}`)
		if res.StatusCode < 400 || strings.Contains(body, hidden) {
			t.Errorf("%v: %d %s", err, res.StatusCode, body)
		}
		envLog(t, p)
	}
	log.SetOutput(before)
	if got := out.String(); strings.Contains(got, hidden) || !strings.Contains(got, "the environment was refused") {
		t.Errorf("the portal's log: %s", got)
	}
	names := &sdk.APIError{Status: 400, Code: "invalid", Problems: []string{"env A is set twice"}}
	if err := withoutValues(names, []sdk.EnvVar{{Name: "A"}, {Name: "B", Value: hidden}}); err != error(names) {
		t.Errorf("an error without values became %v", err)
	}
}
