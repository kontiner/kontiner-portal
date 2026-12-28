package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

type commandCluster struct {
	instancesCluster
	run func(context.Context) (*sdk.ExecResult, error)
}

func newCommands() *commandCluster {
	return &commandCluster{instancesCluster{changingCluster: newChanging()}, func(context.Context) (*sdk.ExecResult, error) {
		return &sdk.ExecResult{ExitCode: 3, Stdout: []byte("out " + hidden + "\xff"), Stderr: []byte("err")}, nil
	}}
}

func (c *commandCluster) GetBox(ctx context.Context, name string) (*sdk.Box, error) {
	b, err := c.instancesCluster.GetBox(ctx, name)
	if err == nil {
		b.Instances[3].Workload = "agent"
	}
	return b, err
}

func (c *commandCluster) Exec(ctx context.Context, instance string, command []string, o sdk.ExecOptions) (*sdk.ExecResult, error) {
	c.set(func() { c.calls = append(c.calls, fmt.Sprintf("%s %q %s", instance, command, o.Timeout)) })
	return c.run(ctx)
}

const commandWeb = "/api/boxes/shop/instances/shop-web-aa/command"

func commandBody(seconds int, command ...string) string {
	return asJSON(CommandRequest{command, seconds, password})
}

// commandLog is what the activity log says about commands, oldest first. No
// entry may have an argument, output, or a password.
func commandLog(t *testing.T, p *portal) []string {
	t.Helper()
	entries, err := p.cfg.Log.List(t.Context(), 100, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range slices.Backward(entries) {
		if s := fmt.Sprint(e); strings.Contains(s, hidden) || strings.Contains(s, password) {
			t.Errorf("the log has too much: %+v", e)
		}
		if e.Action == "run command" {
			out = append(out, e.User+" "+e.Target+" "+e.Result)
		}
	}
	return out
}

func TestCommand(t *testing.T) {
	t.Parallel()
	cluster := newCommands()
	p := newPortal(t, cluster)
	c := p.signIn("admin")
	res, got := p.do(c, "POST", commandWeb, commandBody(30, "/bin/echo", hidden, ""))
	if res.StatusCode != 200 || res.Header.Get("Cache-Control") != "no-store" || strings.TrimSpace(got) != `{"exitCode":3,"stdout":"out `+hidden+`\ufffd","stderr":"err","truncated":false,"timedOut":false}` {
		t.Errorf("%d %s", res.StatusCode, got)
	}
	cluster.run = func(context.Context) (*sdk.ExecResult, error) {
		return &sdk.ExecResult{ExitCode: 137, TimedOut: true, Truncated: true}, nil
	}
	if got := p.want(c, "POST", commandWeb, commandBody(600, "TOKEN="+hidden+" sh"), 200); !strings.Contains(got, `"truncated":true,"timedOut":true`) {
		t.Error(got)
	}
	p.want(c, "POST", "/api/boxes/portal/instances/portal-web-aa/command", commandBody(1, "id"), 200)
	p.want(c, "POST", "/api/boxes/shop/instances/shop-nightly-ee/command", commandBody(1, "id"), 200)
	if want := []string{`shop-web-aa ["/bin/echo" "` + hidden + `" ""] 30s`, `shop-web-aa ["TOKEN=` + hidden + ` sh"] 10m0s`, `portal-web-aa ["id"] 1s`, `shop-nightly-ee ["id"] 1s`}; !slices.Equal(cluster.calls, want) {
		t.Errorf("the master got %q", cluster.calls)
	}
	wantLog(t, commandLog(t, p), `admin shop/shop-web-aa started: "/bin/echo"`, `admin shop/shop-web-aa ended: "/bin/echo": exit code 3`,
		`admin shop/shop-web-aa started: "TOKEN"`, `admin shop/shop-web-aa stopped after 600 s: "TOKEN"`,
		`admin portal/portal-web-aa started: "id"`, `admin portal/portal-web-aa stopped after 1 s: "id"`,
		`admin shop/shop-nightly-ee started: "id"`, `admin shop/shop-nightly-ee stopped after 1 s: "id"`)
}

func TestCommandRefused(t *testing.T) {
	t.Parallel()
	cluster := newCommands()
	p := newPortal(t, cluster)
	for _, who := range []string{"viewer", "operator", "shop-operator", "new-admin"} {
		p.want(p.signIn(who), "POST", commandWeb, commandBody(30, "id"), 403)
	}
	p.want(p.browser(), "POST", commandWeb, commandBody(30, "id"), 401)
	c := p.signIn("admin")
	many := slices.Repeat([]string{"x"}, maxArgs+1)
	for _, x := range []struct {
		at, body string
		status   int
		code     string
	}{
		{"ghost/instances/shop-web-aa", commandBody(30, "id"), 404, ""}, {"billing/instances/shop-web-aa", commandBody(30, "id"), 404, "not_found"}, {"shop/instances/gone", commandBody(30, "id"), 404, "not_found"},
		{"shop/instances/shop-agent-dd", commandBody(30, "id"), 403, "plugin_managed"}, {"plugin-vault/instances/plugin-vault-web-aa", commandBody(30, "id"), 403, "plugin_managed"},
		{"shop/instances/shop-web-aa", ``, 400, "invalid"}, {"shop/instances/shop-web-aa", commandBody(30), 400, "invalid"}, {"shop/instances/shop-web-aa", commandBody(30, "", "x"), 400, "invalid"},
		{"shop/instances/shop-web-aa", commandBody(0, "id"), 400, "invalid"}, {"shop/instances/shop-web-aa", commandBody(601, "id"), 400, "invalid"}, {"shop/instances/shop-web-aa", commandBody(30, "id", "a\x00"), 400, "invalid"},
		{"shop/instances/shop-web-aa", commandBody(30, many...), 400, "invalid"}, {"shop/instances/shop-web-aa", commandBody(30, "id", strings.Repeat("x", maxArgBytes)), 400, "invalid"},
	} {
		if got := p.want(c, "POST", "/api/boxes/"+x.at+"/command", x.body, x.status); x.code != "" && code(t, got) != x.code {
			t.Errorf("%s: %s", x.at, got)
		}
	}
	// The session alone is not enough, and guessing gets slower.
	for i, body := range []string{asJSON(CommandRequest{[]string{"id", hidden}, 30, ""}), asJSON(CommandRequest{[]string{"id"}, 30, strings.Repeat("x", 5000)}), asJSON(CommandRequest{[]string{"id"}, 30, "wrong " + hidden})} {
		if got := code(t, p.want(c, "POST", commandWeb, body, 403)); got != "wrong_password" {
			t.Error(i, got)
		}
	}
	p.want(c, "POST", commandWeb, asJSON(CommandRequest{[]string{"id"}, 30, "wrong"}), 403)
	if got := code(t, p.want(c, "POST", commandWeb, commandBody(30, "id"), 429)); got != "too_many_attempts" {
		t.Error(got)
	}
	p.want(c, "GET", "/api/session", "", 200) // still signed in
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	refused := `admin shop/shop-web-aa refused: "id": wrong password`
	wantLog(t, commandLog(t, p), `admin shop/shop-agent-dd refused: "id": managed by a plugin`, `admin plugin-vault/plugin-vault-web-aa refused: "id": managed by a plugin`, refused, refused, refused, refused, `admin shop/shop-web-aa refused: "id": too many wrong passwords`)
	if got := p.want(c, "GET", "/api/boxes/shop/instances/shop-agent-dd", "", 200); !strings.Contains(got, `"plugin":true`) {
		t.Error(got)
	}
}

// Not parallel: it reads the portal's own log.
func TestCommandErrors(t *testing.T) {
	var out lines
	before := log.Writer()
	log.SetOutput(&out)
	defer log.SetOutput(before)
	for _, x := range []struct {
		err       error
		status    int
		code, end string
	}{
		{&sdk.APIError{Status: 404, Code: "not_found"}, 404, "no_instance", `refused: "id": no such instance`},
		{&sdk.APIError{Status: 400, Code: "invalid", Message: hidden}, 400, "invalid", `refused: "id": not valid`},
		{&sdk.APIError{Status: 501, Code: "incompatible_version", Message: hidden}, 502, "cluster_too_old", `refused: "id": Kontiner is too old`},
		{&sdk.APIError{Status: 409, Code: "conflict", Message: "no such program " + hidden}, 409, "not_run", `refused: "id": it could not run`},
		{&sdk.APIError{Status: 503, Code: "internal", Message: hidden}, 502, "node_down", `refused: "id": the node did not answer`},
		{&sdk.APIError{Status: 502, Code: "internal", Message: hidden}, 502, "result_unknown", `unknown: "id": no answer`},
		{&sdk.APIError{Status: 504, Code: "internal", Message: hidden}, 502, "result_unknown", `unknown: "id": no answer`},
		{&sdk.TransportError{Err: errors.New("dial 10.1.2.3")}, 502, "result_unknown", `unknown: "id": no answer`},
		{&sdk.APIError{Status: 500, Code: "internal", Message: "internal error"}, 502, "cluster_error", `failed: "id": the master answered with an error`},
	} {
		cluster := newCommands()
		cluster.run = func(context.Context) (*sdk.ExecResult, error) { return nil, x.err }
		p := newPortal(t, cluster)
		got := p.want(p.signIn("admin"), "POST", commandWeb, commandBody(30, "id"), x.status)
		if code(t, got) != x.code || strings.Contains(got, "10.1.2.3") || strings.Contains(got, hidden) != (x.code == "not_run") {
			t.Errorf("%v: %s", x.err, got)
		}
		wantLog(t, commandLog(t, p), `admin shop/shop-web-aa started: "id"`, "admin shop/shop-web-aa "+x.end)
	}
	log.SetOutput(before)
	if got := out.Bytes(); bytes.Contains(got, []byte(hidden)) || len(got) == 0 {
		t.Errorf("the portal's log: %s", got)
	}
}

// A command outlasts the time limits that the server has for quick answers,
// and the browser. Not parallel: it changes aliveEvery.
func TestLongCommand(t *testing.T) {
	defer func(d time.Duration) { aliveEvery = d }(aliveEvery)
	cluster := newCommands()
	p := newPortal(t, cluster)
	srv := httptest.NewUnstartedServer(New(p.cfg))
	srv.Config.ReadTimeout, srv.Config.WriteTimeout = 700*time.Millisecond, 700*time.Millisecond
	srv.StartTLS()
	defer srv.Close()
	p.srv = srv
	c := p.signIn("admin")
	wait := func(res *sdk.ExecResult, err error) {
		cluster.run = func(ctx context.Context) (*sdk.ExecResult, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(1500 * time.Millisecond):
				return res, err
			}
		}
	}
	failure := &sdk.APIError{Status: 500, Code: "internal", Message: "internal error"}
	wait(&sdk.ExecResult{Stdout: []byte("late")}, nil)
	if got := p.want(c, "POST", commandWeb, commandBody(30, "id"), 200); !strings.HasPrefix(got, `{"exitCode":0,"stdout":"late"`) {
		t.Errorf("%q", got)
	}
	wait(nil, failure)
	if got := code(t, p.want(c, "POST", commandWeb, commandBody(30, "id"), 502)); got != "cluster_error" {
		t.Error(got)
	}
	aliveEvery = 100 * time.Millisecond
	if got := p.want(c, "POST", commandWeb, commandBody(30, "id"), 200); !strings.HasPrefix(got, "\n\n") || code(t, got) != "cluster_error" {
		t.Errorf("%q", got)
	}

	res, err := c.Post(srv.URL+commandWeb, "application/json", strings.NewReader(commandBody(30, "id")))
	if err != nil {
		t.Fatal(err)
	}
	begun := time.Now()
	if _, err := res.Body.Read(make([]byte, 1)); err != nil || time.Since(begun) > time.Second {
		t.Errorf("no sign of life before the end: %v after %s", err, time.Since(begun))
	}
	_, _ = io.Copy(io.Discard, res.Body)
	if took := time.Since(begun); took < 500*time.Millisecond {
		t.Errorf("the answer ended after %s", took)
	}
	res.Body.Close()

	wait(&sdk.ExecResult{ExitCode: 7}, nil)
	ctx, leave := context.WithTimeout(t.Context(), time.Second)
	defer leave()
	req, _ := http.NewRequestWithContext(ctx, "POST", srv.URL+commandWeb, strings.NewReader(commandBody(30, "left")))
	if res, err := c.Do(req); err == nil {
		if _, err = io.ReadAll(res.Body); err == nil {
			t.Error("the browser did not leave")
		}
	}
	const want = `admin shop/shop-web-aa ended: "left": exit code 7`
	for range 200 {
		if l := commandLog(t, p); l[len(l)-1] == want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("log %q", commandLog(t, p))
}
