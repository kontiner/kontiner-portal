package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/savana-id/kontiner/sdk"
)

const terminalWeb = "/api/boxes/shop/instances/shop-web-aa/terminal"

// sessionsCluster has a master that speaks Kontiner's session protocol. Its
// programs are "sh", which repeats its input until "exit N", "flood", which
// prints without end, "deaf", which reads nothing, and "lost", whose
// connection breaks.
type sessionsCluster struct {
	*commandCluster
	client  *sdk.Client
	fail    error
	running atomic.Int32
	printed atomic.Int64
	wake    chan struct{}
}

func (c *sessionsCluster) StartSession(ctx context.Context, instance string, command []string, o sdk.SessionOptions) (*sdk.Session, error) {
	c.set(func() {
		c.calls = append(c.calls, fmt.Sprintf("%s %q %v %v %dx%d %s", instance, command, o.Stdin, o.TTY, o.Cols, o.Rows, o.Term))
	})
	if c.fail != nil {
		return nil, c.fail
	}
	return c.client.StartSession(ctx, instance, command, o)
}

func newSessions(t *testing.T) *sessionsCluster {
	c := &sessionsCluster{commandCluster: newCommands(), wake: make(chan struct{})}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.running.Add(1)
		defer c.running.Add(-1)
		rc := http.NewResponseController(w)
		_ = rc.EnableFullDuplex()
		read := func() (byte, []byte, error) {
			var head [5]byte
			if _, err := io.ReadFull(r.Body, head[:]); err != nil {
				return 0, nil, err
			}
			p := make([]byte, binary.BigEndian.Uint32(head[1:]))
			_, err := io.ReadFull(r.Body, p)
			return head[0], p, err
		}
		send := func(kind byte, p []byte) error {
			_, err := w.Write(append(binary.BigEndian.AppendUint32([]byte{kind}, uint32(len(p))), p...))
			return errors.Join(err, rc.Flush())
		}
		_, raw, err := read()
		var start struct{ Command []string }
		if err != nil || json.Unmarshal(raw, &start) != nil {
			return
		}
		w.WriteHeader(200)
		_ = rc.Flush()
		switch start.Command[0] {
		case "lost":
			_ = rc.SetReadDeadline(time.Now()) // or the server waits for the input
			panic(http.ErrAbortHandler)
		case "missing":
			_ = send(18, []byte(`{"error":"no such program `+hidden+`"}`))
			return
		case "deaf":
			<-c.wake
			return
		case "flood":
			for p := bytes.Repeat([]byte("x"), 32<<10); send(16, p) == nil; {
				c.printed.Add(int64(len(p)))
			}
			return
		}
		for {
			kind, p, err := read()
			if err != nil {
				return
			}
			switch code, exit := strings.CutPrefix(string(p), "exit "); {
			case kind == 4:
				_ = send(16, append([]byte("size "), p...))
			case exit:
				_ = send(18, []byte(`{"exitCode":`+code+`}`))
				return
			default:
				_ = send(16, p)
			}
		}
	}))
	t.Cleanup(srv.Close)
	client, err := sdk.New(sdk.Config{Server: srv.URL, TLSConfig: srv.Client().Transport.(*http.Transport).TLSClientConfig, Retries: -1})
	if err != nil {
		t.Fatal(err)
	}
	c.client = client
	return c
}

// window is a terminal in a browser.
type window struct {
	t *testing.T
	*websocket.Conn
}

func (p *portal) terminal(c *http.Client, path string, req any) window {
	p.t.Helper()
	conn, res, err := websocket.Dial(p.t.Context(), p.srv.URL+path, &websocket.DialOptions{HTTPClient: c, HTTPHeader: http.Header{"Origin": {p.srv.URL}}})
	if err != nil {
		p.t.Fatal(res, err)
	}
	p.t.Cleanup(func() { conn.CloseNow() })
	conn.SetReadLimit(1 << 20)
	w := window{p.t, conn}
	w.send(websocket.MessageText, asJSON(req))
	return w
}

func (w window) send(kind websocket.MessageType, s string) {
	w.t.Helper()
	if err := w.Write(w.t.Context(), kind, []byte(s)); err != nil {
		w.t.Fatal(err)
	}
}

func (w window) want(kind websocket.MessageType, want string) {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(w.t.Context(), 10*time.Second)
	defer cancel()
	got, p, err := w.Read(ctx)
	if err != nil || got != kind || !strings.Contains(string(p), want) {
		w.t.Fatalf("%v %q %v, want %v %q", got, p, err, kind, want)
	}
}

// closed checks that nothing comes after the last message.
func (w window) closed() {
	w.t.Helper()
	ctx, cancel := context.WithTimeout(w.t.Context(), 10*time.Second)
	defer cancel()
	if _, p, err := w.Read(ctx); websocket.CloseStatus(err) != websocket.StatusNormalClosure {
		w.t.Errorf("not closed: %q %v", p, err)
	}
}

func shell(command ...string) TerminalRequest { return TerminalRequest{command, password, 80, 24} }

// terminalLog waits until no command runs, and returns what the activity log
// says about terminals, without the durations.
func terminalLog(t *testing.T, p *portal, c *sessionsCluster, n int) []string {
	t.Helper()
	var out []string
	for range 500 {
		out = nil
		entries, err := p.cfg.Log.List(t.Context(), 100, 0, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range slices.Backward(entries) {
			if s := fmt.Sprint(e); strings.Contains(s, hidden) || strings.Contains(s, password) {
				t.Errorf("the log has too much: %+v", e)
			}
			if e.Action == "terminal" {
				if rest, ok := strings.CutPrefix(e.Result, "ended after "); ok {
					_, rest, _ = strings.Cut(rest, ": ")
					e.Result = "ended: " + rest
				}
				out = append(out, e.User+" "+e.Target+" "+e.Result)
			}
		}
		if len(out) >= n && c.running.Load() == 0 {
			return out
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Errorf("%d commands still run; log %q", c.running.Load(), out)
	return out
}

func TestTerminal(t *testing.T) {
	t.Parallel()
	cluster := newSessions(t)
	p := newPortal(t, cluster)
	c := p.signIn("admin")
	w := p.terminal(c, terminalWeb, shell("/bin/sh", hidden))
	w.want(websocket.MessageText, `{"open":true}`)
	w.send(websocket.MessageBinary, "ls "+hidden+"\xff\x00\r")
	w.want(websocket.MessageBinary, "ls "+hidden+"\xff\x00\r")
	w.send(websocket.MessageText, `{"cols":100,"rows":30}`)
	w.want(websocket.MessageBinary, `size {"cols":100,"rows":30}`)
	w.send(websocket.MessageBinary, "exit 5")
	w.want(websocket.MessageText, `{"open":false,"exitCode":5}`)
	w.closed()
	w = p.terminal(c, terminalWeb, shell("missing"))
	w.want(websocket.MessageText, `{"open":true}`)
	w.want(websocket.MessageText, "no such program "+hidden)
	w.closed()
	w = p.terminal(c, terminalWeb, shell("lost"))
	w.want(websocket.MessageText, `{"open":true}`)
	w.want(websocket.MessageText, `"code":"broken","message":"The connection to the command broke."`)
	w = p.terminal(c, terminalWeb, shell("sh"))
	w.want(websocket.MessageText, `{"open":true}`)
	w.CloseNow() // the browser leaves
	const at = "admin shop/shop-web-aa "
	wantLog(t, terminalLog(t, p, cluster, 8), at+`started: "/bin/sh"`, at+`ended: "/bin/sh": exit code 5`,
		at+`started: "missing"`, at+`ended: "missing": it could not run, or the connection to it broke`,
		at+`started: "lost"`, at+`ended: "lost": it could not run, or the connection to it broke`,
		at+`started: "sh"`, at+`ended: "sh": the browser left`)
	if want := `shop-web-aa ["/bin/sh" "` + hidden + `"] true true 80x24 xterm-256color`; cluster.calls[0] != want {
		t.Errorf("the master got %q", cluster.calls[0])
	}
}

func TestTerminalRefused(t *testing.T) {
	t.Parallel()
	cluster := newSessions(t)
	p := newPortal(t, cluster)
	upgrade := []string{"Connection", "Upgrade", "Upgrade", "websocket", "Sec-WebSocket-Version", "13", "Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ=="}
	own := append(slices.Clone(upgrade), "Origin", p.srv.URL)
	for _, who := range []string{"viewer", "operator", "shop-operator", "new-admin"} {
		if res, body := p.do(p.signIn(who), "GET", terminalWeb, "", own...); res.StatusCode != 403 {
			t.Errorf("%s: %d %s", who, res.StatusCode, body)
		}
	}
	if res, _ := p.do(p.browser(), "GET", terminalWeb, "", own...); res.StatusCode != 401 {
		t.Errorf("nobody: %d", res.StatusCode)
	}
	c := p.signIn("admin")
	port := p.srv.URL[strings.LastIndex(p.srv.URL, ":"):]
	for _, origin := range []string{"", "null", "https://evil.example", "https://evil.example" + port, "https://127.0.0.1:1", "https://localhost" + port, p.srv.URL + ".evil.example"} {
		if res, body := p.do(c, "GET", terminalWeb, "", append(slices.Clone(upgrade), "Origin", origin)...); res.StatusCode != 403 || code(t, body) != "other_website" {
			t.Errorf("origin %q: %d %s", origin, res.StatusCode, body)
		}
	}
	if res, body := p.do(c, "GET", "/api/boxes/billing/instances/shop-web-aa/terminal", "", own...); res.StatusCode != 404 {
		t.Errorf("an instance of another Box: %d %s", res.StatusCode, body)
	}
	many := slices.Repeat([]string{"x"}, maxArgs+1)
	for _, x := range []struct {
		path string
		req  any
		want string
	}{
		{"/api/boxes/shop/instances/shop-agent-dd/terminal", shell("sh"), "plugin_managed"},
		{"/api/boxes/plugin-vault/instances/plugin-vault-web-aa/terminal", shell("sh"), "plugin_managed"},
		{terminalWeb, "x", "invalid"}, {terminalWeb, shell(), "invalid"}, {terminalWeb, shell(many...), "invalid"}, {terminalWeb, shell("a\x00"), "invalid"},
		{terminalWeb, TerminalRequest{[]string{"sh"}, password, 0, 24}, "invalid"}, {terminalWeb, TerminalRequest{[]string{"sh"}, password, 80, 1001}, "invalid"},
		{terminalWeb, TerminalRequest{[]string{"sh"}, "", 80, 24}, "wrong_password"}, {terminalWeb, TerminalRequest{[]string{"sh"}, hidden, 80, 24}, "wrong_password"},
		{terminalWeb, TerminalRequest{[]string{"sh"}, "wrong", 80, 24}, "wrong_password"}, // the third makes the next one wait
		{terminalWeb, shell("sh"), "too_many_attempts"},
	} {
		w := p.terminal(c, x.path, x.req)
		w.want(websocket.MessageText, `"code":"`+x.want+`"`)
		w.closed()
	}
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	wrong := `admin shop/shop-web-aa refused: "sh": wrong password`
	wantLog(t, terminalLog(t, p, cluster, 6), `admin shop/shop-agent-dd refused: "sh": managed by a plugin`, `admin plugin-vault/plugin-vault-web-aa refused: "sh": managed by a plugin`, wrong, wrong, wrong, `admin shop/shop-web-aa refused: "sh": too many wrong passwords`)
}

func TestTerminalNotStarted(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		err       error
		code, end string
	}{
		{&sdk.APIError{Status: 503, Code: "internal", Message: "too many exec sessions open (64); try again later"}, "too_many_terminals", `refused: "sh": too many terminals`},
		{&sdk.APIError{Status: 501, Code: "incompatible_version", Message: hidden}, "cluster_too_old", `refused: "sh": Kontiner is too old`},
		{&sdk.APIError{Status: 404, Code: "not_found"}, "no_instance", `refused: "sh": no such instance`},
		{&sdk.TransportError{Err: errors.New("dial " + hidden)}, "result_unknown", `unknown: "sh": no answer`},
	} {
		cluster := newSessions(t)
		cluster.fail = x.err
		p := newPortal(t, cluster)
		w := p.terminal(p.signIn("admin"), terminalWeb, shell("sh"))
		w.want(websocket.MessageText, `"code":"`+x.code+`"`)
		w.closed()
		wantLog(t, terminalLog(t, p, cluster, 2), `admin shop/shop-web-aa started: "sh"`, "admin shop/shop-web-aa "+x.end)
	}
}

// Not parallel: it changes the time limits.
func TestTerminalEnds(t *testing.T) {
	defer func(l terminalLimits) { terminalTimes = l }(terminalTimes)
	terminalTimes = terminalLimits{300 * time.Millisecond, 20 * time.Millisecond, 200 * time.Millisecond, time.Minute}
	cluster := newSessions(t)
	p := newPortal(t, cluster)
	open := func(c *http.Client, command string) window {
		w := p.terminal(c, terminalWeb, shell(command))
		w.want(websocket.MessageText, `{"open":true}`)
		return w
	}
	log := []string{}
	ended := func(program, why string) {
		t.Helper()
		log = append(log, `admin shop/shop-web-aa started: "`+program+`"`, `admin shop/shop-web-aa ended: "`+program+`": `+why)
		wantLog(t, terminalLog(t, p, cluster, len(log)), log...)
	}

	// Signing out ends the terminals of that session, and only those.
	c, other := p.signIn("admin"), p.signIn("admin")
	w, stays := open(c, "sh"), open(other, "sh2")
	p.want(c, "DELETE", "/api/session", "", 204)
	w.want(websocket.MessageText, `"code":"signed_out"`)
	w.closed()
	time.Sleep(100 * time.Millisecond)
	stays.send(websocket.MessageBinary, "still here")
	stays.want(websocket.MessageBinary, "still here")
	stays.send(websocket.MessageBinary, "exit 0")
	stays.want(websocket.MessageText, `"exitCode":0`)
	log = append(log, `admin shop/shop-web-aa started: "sh"`, `admin shop/shop-web-aa started: "sh2"`,
		`admin shop/shop-web-aa ended: "sh": signed out, or no longer an admin`, `admin shop/shop-web-aa ended: "sh2": exit code 0`)
	wantLog(t, terminalLog(t, p, cluster, 4), log...)

	// Without input or output it ends; either keeps it.
	terminalTimes.idle = 500 * time.Millisecond
	w = open(other, "sh")
	for range 8 {
		time.Sleep(100 * time.Millisecond)
		w.send(websocket.MessageBinary, "x")
		w.want(websocket.MessageBinary, "x")
	}
	w.want(websocket.MessageText, `"code":"idle"`)
	w.closed()
	ended("sh", "nothing happened for 500ms")
	terminalTimes.idle = time.Minute

	// Output waits for a browser that does not show it.
	cluster.printed.Store(0)
	w = open(other, "flood")
	got := 0
	for got < maxUnseen {
		_, b, err := w.Read(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		got += len(b)
	}
	quiet, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	_, b, err := w.Read(quiet) // this also closes the connection
	cancel()
	if err == nil {
		t.Errorf("%d more bytes, though none were seen", len(b))
	}
	ended("flood", "the browser left")

	w = open(other, "flood")
	for got = 0; got < 4*maxUnseen; {
		_, b, err := w.Read(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		got += len(b)
		w.send(websocket.MessageText, fmt.Sprintf(`{"seen":%d}`, len(b)))
	}
	w.CloseNow()
	ended("flood", "the browser left")

	// A command that reads nothing does not collect input without end.
	w = open(other, "deaf")
	big := strings.Repeat("x", 60<<10)
	for range 2000 {
		if w.Write(t.Context(), websocket.MessageBinary, []byte(big)) != nil {
			break
		}
	}
	close(cluster.wake)
	ended("deaf", "the command does not read its input")

	// A browser that vanished without a word does not answer a ping.
	open(other, "sh") // nothing reads from here on, so nothing answers
	ended("sh", "the browser left")

	// Nothing waits for a first message that does not come.
	conn, _, err := websocket.Dial(t.Context(), p.srv.URL+terminalWeb, &websocket.DialOptions{HTTPClient: other, HTTPHeader: http.Header{"Origin": {p.srv.URL}}})
	if err != nil {
		t.Fatal(err)
	}
	begun := time.Now()
	if _, _, err := conn.Read(t.Context()); err == nil || time.Since(begun) > 5*time.Second {
		t.Errorf("%v after %s", err, time.Since(begun))
	}
}
