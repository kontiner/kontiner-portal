package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

// configCluster keeps Configs as Kontiner does. Workload web uses "used".
type configCluster struct {
	*changingCluster
	configs map[string]*sdk.BoxConfig // by Box/name
	n       int                       // of the latest version
	old     bool                      // the master is too old for versions
	busy    bool
	getErr  error
}

func newConfigs() *configCluster {
	c := &configCluster{changingCluster: newChanging(), configs: map[string]*sdk.BoxConfig{}}
	for _, at := range []string{"shop/used", "shop/free", "shop/vault", "billing/used", "portal/used", "plugin-vault/used"} {
		c.put(at, map[string]string{"MODE": "slow", "db.ini": hidden, "EMPTY": ""})
	}
	c.configs["shop/vault"].Source = "vault:x"
	return c
}

func (c *configCluster) put(at string, data map[string]string) {
	c.n++
	_, name, _ := strings.Cut(at, "/")
	c.configs[at] = &sdk.BoxConfig{Name: name, Data: data, Version: fmt.Sprintf("v%d", c.n), UpdatedAt: time.Date(2026, 12, 28, 1, 2, 3, 0, time.UTC)}
}

func (c *configCluster) GetBox(ctx context.Context, name string) (*sdk.Box, error) {
	b, err := c.changingCluster.GetBox(ctx, name)
	if err == nil {
		b.Workloads[0].Configs = []string{"used"}
	}
	return b, err
}

func (c *configCluster) ListConfigs(context.Context) (out []sdk.ConfigSummary, _ error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for at, x := range c.configs {
		box, _, _ := strings.Cut(at, "/")
		meta := sdk.BoxConfigMetadata{Name: x.Name, Keys: slices.Sorted(maps.Keys(x.Data)), Source: x.Source, UpdatedAt: x.UpdatedAt, Version: x.Version}
		if c.old {
			meta.Version = ""
		}
		out = append(out, sdk.ConfigSummary{Box: box, BoxConfigMetadata: meta})
	}
	return out, c.getErr
}

func (c *configCluster) GetConfig(_ context.Context, box, name string) (*sdk.BoxConfig, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	x := c.configs[box+"/"+name]
	if c.getErr != nil || x == nil {
		return nil, cmpErr(c.getErr, &sdk.APIError{Status: 404, Code: "not_found"})
	}
	out := *x
	if c.old {
		out.Version = ""
	}
	return &out, nil
}

func cmpErr(err, other error) error {
	if err != nil {
		return err
	}
	return other
}

// arrive is what both changes do first.
func (c *configCluster) arrive(call, at, version string) error {
	c.calls = append(c.calls, call)
	if c.race != nil {
		c.race()
		c.race = nil
	}
	now := ""
	if x := c.configs[at]; x != nil {
		now = x.Version
	}
	switch {
	case c.scaleErr != nil:
		return c.scaleErr
	case c.old:
		return fmt.Errorf("%w: upgrade it", sdk.ErrIncompatible)
	case now != version:
		return &sdk.APIError{Status: 412, Code: "conflict", Message: "the Config has changed"}
	}
	return nil
}

func (c *configCluster) SetConfigAt(_ context.Context, box, name, version string, data map[string]string) (*sdk.ConfigChange, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	raw, _ := json.Marshal(data)
	if err := c.arrive(fmt.Sprintf("set %s/%s at %q %s", box, name, version, raw), box+"/"+name, version); err != nil {
		return nil, err
	}
	c.put(box+"/"+name, data)
	out := &sdk.ConfigChange{}
	if name == "used" {
		out.Workloads = []string{"web"}
		if c.busy {
			out.Warning = "later"
			return out, nil
		}
		c.revision++
		out.Rollout = &sdk.Result{OperationID: fmt.Sprintf("op-%d", c.revision), Box: box, Revision: c.revision, Phase: sdk.PhaseRunning, Changed: true}
		c.operations[out.Rollout.OperationID] = out.Rollout
	}
	return out, nil
}

func (c *configCluster) DeleteConfigAt(_ context.Context, box, name, version string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if err := c.arrive(fmt.Sprintf("delete %s/%s at %q", box, name, version), box+"/"+name, version); err != nil {
		return err
	}
	if name == "used" {
		return &sdk.APIError{Status: 409, Code: "conflict", Message: "in use"}
	}
	delete(c.configs, box+"/"+name)
	return nil
}

func configLog(t *testing.T, p *portal) []string {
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
		if strings.HasSuffix(e.Action, "config") {
			out = append(out, e.User+" "+e.Action+" "+e.Target+" "+e.Result)
		}
	}
	return out
}

func wantLog(t *testing.T, got []string, want ...string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("log\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestListConfigs(t *testing.T) {
	t.Parallel()
	cluster := newConfigs()
	p := newPortal(t, cluster)
	const rest = `"keys":["EMPTY","MODE","db.ini"],"synced":%v,"version":"v%d","updatedAt":"2026-12-28T01:02:03Z","workloads":[%s]}`
	want := `[{"name":"free",` + fmt.Sprintf(rest, false, 2, "") + `,{"name":"used",` + fmt.Sprintf(rest, false, 1, `"web"`) + `,{"name":"vault",` + fmt.Sprintf(rest, true, 3, "") + `]`
	for _, who := range []string{"viewer", "operator", "admin", "shop-viewer"} {
		if got := strings.TrimSpace(p.want(p.signIn(who), "GET", "/api/boxes/shop/configs", "", 200)); got != want {
			t.Errorf("%s: %s\nwant %s", who, got, want)
		}
	}
	p.want(p.browser(), "GET", "/api/boxes/shop/configs", "", 401)
	p.want(p.signIn("shop-viewer"), "GET", "/api/boxes/billing/configs", "", 404)
	p.want(p.signIn("viewer"), "GET", "/api/boxes/ghost/configs", "", 404)
	cluster.set(func() { cluster.getErr = &sdk.TransportError{Err: errors.New("dial 10.1.2.3")} })
	if got := p.want(p.signIn("viewer"), "GET", "/api/boxes/shop/configs", "", 502); strings.Contains(got, "10.1.2.3") {
		t.Error(got)
	}
	cluster.set(func() { cluster.getErr, cluster.configs = nil, nil })
	if got := strings.TrimSpace(p.want(p.signIn("viewer"), "GET", "/api/boxes/shop/configs", "", 200)); got != "[]" {
		t.Errorf("no Configs: %s", got)
	}
}

func TestRevealKey(t *testing.T) {
	t.Parallel()
	p := newPortal(t, newConfigs())
	const body = `{"name":"db.ini"}`
	for _, who := range []string{"operator", "shop-operator"} {
		res, got := p.do(p.signIn(who), "POST", "/api/boxes/shop/configs/used/reveal", body)
		if res.StatusCode != 200 || strings.TrimSpace(got) != `{"value":"`+hidden+`","version":"v1"}` || res.Header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %s", who, res.StatusCode, got)
		}
	}
	p.want(p.signIn("operator"), "POST", "/api/boxes/shop/configs/vault/reveal", body, 200) // synced ones can be read
	for _, x := range []struct {
		who, path, body string
		status          int
	}{
		{"viewer", "shop/configs/used", body, 403}, {"shop-viewer", "shop/configs/used", body, 403}, {"new-admin", "shop/configs/used", body, 403},
		{"shop-operator", "billing/configs/used", body, 404}, {"operator", "ghost/configs/used", body, 404}, {"operator", "shop/configs/ghost", body, 404},
		{"operator", "portal/configs/used", body, 403}, {"operator", "shop/configs/used", `{"name":"GONE"}`, 404},
		{"operator", "shop/configs/used", `{}`, 400}, {"operator", "shop/configs/used", `{"name":"a b"}`, 400}, {"operator", "shop/configs/Not_A", body, 400},
	} {
		if got := p.want(p.signIn(x.who), "POST", "/api/boxes/"+x.path+"/reveal", x.body, x.status); strings.Contains(got, hidden) {
			t.Errorf("%+v: %s", x, got)
		}
	}
	p.want(p.browser(), "POST", "/api/boxes/shop/configs/used/reveal", body, 401)
	p.want(p.signIn("admin"), "POST", "/api/boxes/portal/configs/used/reveal", body, 200)
	wantLog(t, configLog(t, p), "operator show config shop/used shown: db.ini", "shop-operator show config shop/used shown: db.ini", "operator show config shop/vault shown: db.ini",
		"operator show config portal/used refused: db.ini: the portal's own Box", "admin show config portal/used shown: db.ini")
}

func TestSetConfig(t *testing.T) {
	t.Parallel()
	const free = "/api/boxes/shop/configs/free"
	for _, x := range []struct {
		path, body, answer, call, log string
		busy                          bool
	}{
		{free, `{"set":{"MODE":"fast","new.conf":"a\nb"},"remove":["EMPTY"],"version":"v2"}`, `{"operation":""}`,
			`set shop/free at "v2" {"MODE":"fast","db.ini":"` + hidden + `","new.conf":"a\nb"}`, "saved: set MODE, new.conf; removed EMPTY: no workload uses it", false},
		{"/api/boxes/shop/configs/new", `{"set":{"A":""},"version":""}`, `{"operation":""}`, `set shop/new at "" {"A":""}`, "saved: new Config, set A: no workload uses it", false},
		{"/api/boxes/shop/configs/used", `{"remove":["MODE"],"version":"v1"}`, `{"operation":"op-5"}`, `set shop/used at "v1" {"EMPTY":"","db.ini":"` + hidden + `"}`, "started: removed MODE", false},
		{"/api/boxes/shop/configs/used", `{"set":{"MODE":""},"version":"v1"}`, `{"operation":"","later":true}`, `set shop/used at "v1" {"EMPTY":"","MODE":"","db.ini":"` + hidden + `"}`, "saved: set MODE: rolled out after the change in progress", true},
	} {
		cluster := newConfigs()
		cluster.busy = x.busy
		p := newPortal(t, cluster)
		if got := strings.TrimSpace(p.want(p.signIn("shop-operator"), "POST", x.path, x.body, 202)); got != x.answer {
			t.Errorf("%s: %s", x.body, got)
		}
		if !slices.Equal(cluster.calls, []string{x.call}) {
			t.Errorf("the master got %q\nwant %q", cluster.calls, x.call)
		}
		wantLog(t, configLog(t, p), "shop-operator change config "+strings.TrimPrefix(strings.Replace(x.path, "/configs", "", 1), "/api/boxes/")+" "+x.log)
	}
}

func TestSetConfigRefused(t *testing.T) {
	t.Parallel()
	cluster := newConfigs()
	p := newPortal(t, cluster)
	const body = `{"set":{"MODE":"` + hidden + `"},"version":"%s"}`
	big := func(n int) string { return strings.Repeat("x", n) }
	many := map[string]string{}
	for i := range 62 {
		many[fmt.Sprint("K", i)] = ""
	}
	for _, x := range []struct {
		who, at, body string
		status        int
		code          string
	}{
		{"viewer", "shop/configs/used", fmt.Sprintf(body, "v1"), 403, "forbidden"}, {"shop-viewer", "shop/configs/used", fmt.Sprintf(body, "v1"), 403, "forbidden"},
		{"shop-operator", "billing/configs/used", fmt.Sprintf(body, "v4"), 404, ""}, {"operator", "ghost/configs/used", fmt.Sprintf(body, "v1"), 404, ""},
		{"operator", "portal/configs/used", fmt.Sprintf(body, "v5"), 403, "forbidden"}, {"admin", "plugin-vault/configs/used", fmt.Sprintf(body, "v6"), 403, "plugin_managed"},
		{"admin", "shop/configs/vault", fmt.Sprintf(body, "v3"), 403, "synced"},
		{"operator", "shop/configs/used", fmt.Sprintf(body, "v9"), 409, "config_changed"}, {"operator", "shop/configs/used", fmt.Sprintf(body, ""), 409, "config_changed"},
		{"operator", "shop/configs/gone", fmt.Sprintf(body, "v1"), 409, "config_changed"},
		{"operator", "shop/configs/Not_A", fmt.Sprintf(body, ""), 400, "invalid"},
		{"operator", "shop/configs/used", ``, 400, "invalid"}, {"operator", "shop/configs/used", `{"version":"v1"}`, 400, "invalid"},
		{"operator", "shop/configs/used", `{"set":{"../x":""},"version":"v1"}`, 400, "invalid"}, {"operator", "shop/configs/used", `{"remove":["` + hidden + ` "],"version":"v1"}`, 400, "invalid"},
		{"operator", "shop/configs/used", `{"set":{"A":"\u0000"},"version":"v1"}`, 400, "invalid"},
		{"operator", "shop/configs/used", `{"remove":["GONE"],"version":"v1"}`, 400, "invalid"}, {"operator", "shop/configs/used", `{"remove":["MODE","MODE"],"version":"v1"}`, 400, "invalid"},
		{"operator", "shop/configs/used", `{"set":{"MODE":"x"},"remove":["MODE"],"version":"v1"}`, 400, "invalid"},
		{"operator", "shop/configs/used", `{"set":{"MODE":"slow"},"version":"v1"}`, 400, "invalid"},
		{"operator", "shop/configs/used", `{"remove":["MODE","db.ini","EMPTY"],"version":"v1"}`, 400, "invalid"},
		{"operator", "shop/configs/used", asJSON(ConfigRequest{Set: many, Version: "v1"}), 400, "invalid"},
		{"operator", "shop/configs/new", asJSON(ConfigRequest{Set: map[string]string{"A": big(maxConfigBytes)}}), 400, "invalid"},
	} {
		if got := p.want(p.signIn(x.who), "POST", "/api/boxes/"+x.at, x.body, x.status); x.code != "" && code(t, got) != x.code || strings.Contains(got, hidden) {
			t.Errorf("%s %s %.80s: %s", x.who, x.at, x.body, got)
		}
	}
	p.want(p.browser(), "POST", "/api/boxes/shop/configs/used", fmt.Sprintf(body, "v1"), 401)
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	configLog(t, p)
	p.want(p.signIn("operator"), "POST", "/api/boxes/shop/configs/new", asJSON(ConfigRequest{Set: map[string]string{"A": strings.Repeat("\n", maxConfigBytes-1)}}), 202) // twice as long in JSON
	p.want(p.signIn("admin"), "POST", "/api/boxes/portal/configs/used", fmt.Sprintf(body, "v5"), 202)

	// Changed after the portal looked.
	cluster.set(func() { cluster.race = func() { cluster.put("shop/free", map[string]string{"MODE": "theirs"}) } })
	if got := code(t, p.want(p.signIn("operator"), "POST", "/api/boxes/shop/configs/free", fmt.Sprintf(body, "v2"), 409)); got != "config_changed" {
		t.Error(got)
	}
	if got := cluster.configs["shop/free"].Data["MODE"]; got != "theirs" {
		t.Errorf("the other change is lost: %s", got)
	}
}

func TestDeleteConfig(t *testing.T) {
	t.Parallel()
	cluster := newConfigs()
	p := newPortal(t, cluster)
	for _, x := range []struct {
		who, at, body string
		status        int
		code          string
	}{
		{"viewer", "shop/configs/free", `{"version":"v2"}`, 403, "forbidden"}, {"shop-operator", "billing/configs/used", `{"version":"v4"}`, 404, ""},
		{"operator", "portal/configs/used", `{"version":"v5"}`, 403, "forbidden"}, {"admin", "plugin-vault/configs/used", `{"version":"v6"}`, 403, "plugin_managed"},
		{"operator", "shop/configs/free", ``, 400, "invalid"}, {"operator", "shop/configs/free", `{}`, 400, "invalid"},
		{"operator", "shop/configs/free", `{"version":"v1"}`, 409, "config_changed"}, {"operator", "shop/configs/gone", `{"version":"v1"}`, 409, "config_changed"},
		{"admin", "shop/configs/vault", `{"version":"v3"}`, 403, "synced"},
	} {
		if got := p.want(p.signIn(x.who), "DELETE", "/api/boxes/"+x.at, x.body, x.status); x.code != "" && code(t, got) != x.code {
			t.Errorf("%+v: %s", x, got)
		}
	}
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	c := p.signIn("shop-operator")
	if got := code(t, p.want(c, "DELETE", "/api/boxes/shop/configs/used", `{"version":"v1"}`, 409)); got != "in_use" {
		t.Error(got)
	}
	cluster.set(func() { cluster.race = func() { cluster.put("shop/free", nil) } })
	if got := code(t, p.want(c, "DELETE", "/api/boxes/shop/configs/free", `{"version":"v2"}`, 409)); got != "config_changed" {
		t.Error(got)
	}
	p.want(c, "DELETE", "/api/boxes/shop/configs/free", `{"version":"v7"}`, 202)
	if cluster.configs["shop/free"] != nil {
		t.Error("it is still there")
	}
	log := configLog(t, p)
	wantLog(t, log[len(log)-3:], "shop-operator delete config shop/used refused: the whole Config: in use", "shop-operator delete config shop/free refused: the whole Config: the Config had changed",
		"shop-operator delete config shop/free deleted: the whole Config: no workload used it")
}

// A master without versions: values can be read, and nothing changed.
func TestConfigsOldMaster(t *testing.T) {
	t.Parallel()
	cluster := newConfigs()
	cluster.old = true
	p := newPortal(t, cluster)
	c := p.signIn("operator")
	if got := p.want(c, "GET", "/api/boxes/shop/configs", "", 200); strings.Count(got, `"version":""`) != 3 {
		t.Error(got)
	}
	for _, x := range [][3]string{{"POST", "used", `{"set":{"A":"1"},"version":""}`}, {"POST", "new", `{"set":{"A":"1"},"version":""}`}, {"DELETE", "free", `{"version":"v2"}`}} {
		if got := code(t, p.want(c, x[0], "/api/boxes/shop/configs/"+x[1], x[2], 502)); got != "cluster_too_old" {
			t.Errorf("%q: %s", x, got)
		}
	}
	if len(cluster.configs) != 6 {
		t.Error("something changed")
	}
}

// Not parallel: it reads the portal's own log.
func TestConfigErrors(t *testing.T) {
	var out lines
	before := log.Writer()
	log.SetOutput(&out)
	defer log.SetOutput(before)
	for _, x := range []struct {
		get, set error
		status   int
		code     string
		said     string
	}{
		{&sdk.TransportError{Err: errors.New("timeout")}, nil, 502, "cluster_unreachable", "refused: set MODE: the master did not answer"},
		{nil, &sdk.TransportError{Err: errors.New("timeout")}, 502, "result_unknown", "unknown: set MODE: the master did not answer"},
		{nil, &sdk.APIError{Status: 500, Code: "internal", Message: hidden}, 502, "result_unknown", "unknown: set MODE: the master did not answer"}, // it can have saved
		{nil, &sdk.APIError{Status: 409, Code: "conflict", Message: "synced"}, 403, "synced", "refused: set MODE: synced from Vault"},
		{nil, &sdk.APIError{Status: 400, Code: "invalid", Message: "no", Problems: []string{"has " + hidden}}, 400, "invalid", "refused: set MODE: not valid"},
	} {
		cluster := newConfigs()
		cluster.getErr, cluster.scaleErr = x.get, x.set
		p := newPortal(t, cluster)
		got := p.want(p.signIn("operator"), "POST", "/api/boxes/shop/configs/used", `{"set":{"MODE":"fast"},"version":"v1"}`, x.status)
		if code(t, got) != x.code || strings.Contains(got, hidden) {
			t.Errorf("%v %v: %s", x.get, x.set, got)
		}
		wantLog(t, configLog(t, p), "operator change config shop/used "+x.said)
	}
	log.SetOutput(before)
	if got := bytes.TrimSpace(out.Bytes()); bytes.Contains(got, []byte(hidden)) || len(got) == 0 {
		t.Errorf("the portal's log: %s", got)
	}
}
