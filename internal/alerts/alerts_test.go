package alerts

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/db"
)

type fakeCluster struct {
	nodes     []sdk.Node
	err       error
	workloads []sdk.WorkloadSummary
	instances []sdk.Instance
	boxes     []sdk.BoxSummary
	reasons   map[string]string        // of operations
	logs      map[string][]sdk.LogLine // by instance; one without an entry cannot be read
	reads     int                      // of logs
}

func (f *fakeCluster) ListNodes(context.Context) ([]sdk.Node, error) { return f.nodes, f.err }

func (f *fakeCluster) ListWorkloads(context.Context) ([]sdk.WorkloadSummary, error) {
	return f.workloads, f.err
}

func (f *fakeCluster) ListInstances(context.Context) ([]sdk.Instance, error) {
	return f.instances, f.err
}

func (f *fakeCluster) ListBoxes(context.Context) ([]sdk.BoxSummary, error) { return f.boxes, f.err }

func (f *fakeCluster) OperationResult(_ context.Context, id string) (*sdk.Result, error) {
	if r, ok := f.reasons[id]; ok {
		return &sdk.Result{Reason: r}, nil
	}
	return nil, errors.New("down")
}

func (f *fakeCluster) Logs(_ context.Context, o sdk.LogOptions) (*sdk.Logs, error) {
	f.reads++
	if l, ok := f.logs[o.Instance]; ok {
		return &sdk.Logs{Lines: l}, nil
	}
	return &sdk.Logs{Errors: []sdk.LogError{{Instance: o.Instance}}}, nil
}

type lab struct {
	*Service
	t       *testing.T
	nodes   *fakeCluster
	at      time.Time
	sent    []string // channel, event, kind, target
	ids     []string
	fail    map[string]error
	expires time.Time // of the certificate
	db      *sql.DB
}

// newLab has a clock of its own and both channels on, which note what they get.
func newLab(t *testing.T) *lab {
	t.Helper()
	d, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	l := &lab{t: t, nodes: &fakeCluster{}, at: time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC), fail: map[string]error{}, db: d}
	l.restart()
	hook := "http://hook.example/x"
	l.save(Change{SilentMinutes: 5, DiskPercent: 85, CertificateDays: 60,
		ReadyMinutes:  5,
		MemoryPercent: 90,
		Webhook:       &hook,
		Mail:          Mail{Host: "mail.example", Port: 587, Security: StartTLS, From: "portal@example.com", To: []string{"ops@example.com"}}})
	l.pass(settle)
	return l
}

func (l *lab) restart() {
	l.Service = New(l.db, l.nodes, l.expires)
	l.now = func() time.Time { return l.at }
	l.settled = l.at.Add(settle)
	for _, c := range []string{Email, Webhook} {
		l.send[c] = func(_ context.Context, _ Settings, m Message) error {
			if l.fail[c] != nil {
				return l.fail[c]
			}
			l.mu.Lock()
			defer l.mu.Unlock()
			l.sent, l.ids = append(l.sent, c+" "+m.Event+" "+m.Kind+" "+m.Target), append(l.ids, c+m.ID)
			return nil
		}
	}
}

func (l *lab) save(c Change) {
	l.t.Helper()
	if _, err := l.Save(l.t.Context(), c); err != nil {
		l.t.Fatal(err)
	}
}

func (l *lab) pass(d time.Duration) { l.at = l.at.Add(d) }

// node sets the only node: how long it is silent, and how full its disk is in
// tenths of a percent.
func (l *lab) node(silent time.Duration, full int64) {
	l.nodes.nodes = []sdk.Node{{Name: "a", LastHeartbeat: l.at.Add(-silent), FreeDiskBytes: 1000 - full, Usage: &sdk.NodeUsage{DiskBytes: 1000}}}
}

// check runs one round and returns what email got; the webhook must get the same.
func (l *lab) check() []string {
	l.t.Helper()
	l.sent = nil
	if err := l.Check(l.t.Context()); err != nil {
		l.t.Fatal(err)
	}
	if err := l.Deliver(l.t.Context()); err != nil && len(l.fail) == 0 {
		l.t.Fatal(err)
	}
	var mail, hook []string
	for _, s := range l.sent {
		if m, ok := strings.CutPrefix(s, "email "); ok {
			mail = append(mail, m)
		} else {
			hook = append(hook, strings.TrimPrefix(s, "webhook "))
		}
	}
	if len(l.fail) == 0 && !reflect.DeepEqual(mail, hook) {
		l.t.Errorf("email got %q, the webhook %q", mail, hook)
	}
	return mail
}

func (l *lab) want(what string, want ...string) {
	l.t.Helper()
	if got := l.check(); !reflect.DeepEqual(got, want) {
		l.t.Errorf("%s: %q, want %q", what, got, want)
	}
}

const silentStart, silentEnd = "started node_silent a", "ended node_silent a"
const diskStart, diskEnd = "started node_disk a", "ended node_disk a"

func TestSilentNode(t *testing.T) {
	l := newLab(t)
	l.node(0, 100)
	l.want("reports")
	l.node(5*time.Minute, 100)
	l.want("exactly at the limit")
	l.node(5*time.Minute+time.Second, 100)
	l.want("over the limit", silentStart)
	for range 5 {
		l.pass(15 * time.Second)
		l.want("still silent")
	}
	l.node(time.Second, 100)
	l.want("reports again", silentEnd)
	l.want("still fine")
	l.node(time.Hour, 100)
	l.want("a second time", silentStart)
	l.nodes.nodes = nil
	l.want("removed", silentEnd)
	seen := map[string]bool{}
	for _, id := range l.ids {
		if seen[id] {
			t.Errorf("sent twice: %s", id)
		}
		seen[id] = true
	}
	l.nodes.nodes = []sdk.Node{{Name: "new"}}
	l.want("never reported")
}

func TestFullDisk(t *testing.T) {
	l := newLab(t)
	for _, c := range []struct {
		full int64
		want []string
	}{
		{849, nil}, {850, nil}, {851, []string{diskStart}}, {851, nil}, {999, nil},
		{850, nil}, {840, nil}, {831, nil}, {830, []string{diskEnd}}, {850, nil}, {851, []string{diskStart}},
	} {
		l.pass(15 * time.Second)
		l.node(0, c.full)
		l.want(fmt.Sprintf("%.1f%%", float64(c.full)/10), c.want...)
	}
	// What is not known changes nothing.
	l.node(time.Minute, 100)
	l.want("old report")
	l.node(0, 100)
	l.nodes.nodes[0].Usage = nil
	l.want("no measurement")
	l.node(0, 100)
	l.want("empty again", diskEnd)
	l.node(time.Minute, 990)
	l.want("full in an old report")
}

func TestOwnLimits(t *testing.T) {
	l := newLab(t)
	set, _ := l.Settings(t.Context())
	l.save(Change{SilentMinutes: 1, DiskPercent: 60, CertificateDays: 60,
		ReadyMinutes:  5,
		MemoryPercent: 90,
		Mail:          set.Mail})
	l.node(time.Minute, 100)
	l.want("a minute")
	l.node(time.Minute+time.Second, 100)
	l.want("over a minute", silentStart)
	l.node(0, 601)
	if got := strings.Join(l.check(), ","); !strings.Contains(got, silentEnd) || !strings.Contains(got, diskStart) {
		t.Errorf("another limit of the disk: %s", got)
	}
}

// Each change is told once, also when the portal restarts or a channel fails.
func TestNoRepeats(t *testing.T) {
	l := newLab(t)
	l.node(0, 900)
	if err := l.Check(t.Context()); err != nil { // stored, not sent yet
		t.Fatal(err)
	}
	l.restart()
	l.want("after a restart", diskStart)
	l.restart()
	l.pass(settle)
	l.node(0, 900)
	l.want("after another one")

	// Email is down over the end and the next start; the webhook goes on.
	l.fail[Email] = errors.New("no route")
	l.node(0, 100)
	if l.check(); !reflect.DeepEqual(l.sent, []string{"webhook " + diskEnd}) {
		t.Errorf("while email is down: %q", l.sent)
	}
	if p := l.Problems(); p[Email] != "no route" || p[Webhook] != "" {
		t.Errorf("problems: %v", p)
	}
	l.pass(20 * time.Second)
	l.node(0, 900)
	l.check()
	l.fail = map[string]error{}
	l.sent = nil
	if err := l.Deliver(t.Context()); err != nil || len(l.sent) != 0 {
		t.Errorf("did not pause: %q %v", l.sent, err)
	}
	l.pass(time.Minute)
	if err := l.Deliver(t.Context()); err != nil || !reflect.DeepEqual(l.sent, []string{"email " + diskEnd, "email " + diskStart}) {
		t.Errorf("after email is back: %q %v", l.sent, err)
	}
	if p := l.Problems(); len(p) != 0 {
		t.Errorf("problems stay: %v", p)
	}

	// Too old, or for a channel that was turned off: not sent.
	l.fail[Email] = errors.New("no route")
	l.node(0, 100)
	l.check()
	l.fail = map[string]error{}
	l.pass(giveUp + time.Second)
	l.node(0, 100)
	l.want("a day later")
	if err := l.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// A master that is down, or was, says nothing about the nodes.
func TestMasterDown(t *testing.T) {
	l := newLab(t)
	l.node(0, 100)
	l.want("fine")
	l.nodes.err = errors.New("down")
	l.pass(time.Hour)
	l.want("down")
	l.nodes.err = nil // back, but the nodes did not report to it yet
	l.want("just back")
	l.pass(20 * time.Second)
	l.node(0, 100)
	l.want("they report")
	l.node(time.Hour, 100)
	l.want("not settled yet")
	l.pass(settle)
	l.node(time.Hour, 100)
	l.want("silent for real", silentStart)
	l.nodes.err = errors.New("down")
	l.want("an alert stays while the master is down")
	if a, _ := l.Active(t.Context()); len(a) != 1 {
		t.Errorf("active: %+v", a)
	}
	l.restart()
	l.nodes.err = nil
	l.node(time.Hour, 990)
	l.want("a portal that just started")
}

func TestNoChannels(t *testing.T) {
	l := newLab(t)
	none := ""
	l.save(Change{SilentMinutes: 5, DiskPercent: 85, CertificateDays: 60,
		ReadyMinutes:  5,
		MemoryPercent: 90,
		Webhook:       &none})
	l.node(0, 990)
	l.want("nobody to tell")
	if a, _ := l.Active(t.Context()); len(a) != 1 || a[0].Kind != NodeDisk || a[0].Detail != "The disk is 99.0% full; the limit is 85%." {
		t.Errorf("the page shows %+v", a)
	}
	hook := "https://hook.example/"
	l.save(Change{SilentMinutes: 5, DiskPercent: 85, CertificateDays: 60,
		ReadyMinutes:  5,
		MemoryPercent: 90,
		Webhook:       &hook})
	l.check()
	if len(l.sent) != 0 {
		t.Errorf("an old alert was sent to a new channel: %q", l.sent)
	}
}

func TestSettings(t *testing.T) {
	l := newLab(t)
	str := func(s string) *string { return &s }
	mail := Mail{Host: "mail.example", Port: 587, Security: StartTLS, User: "portal", From: "portal@example.com", To: []string{"ops@example.com"}}
	good := Change{SilentMinutes: 5, DiskPercent: 85, CertificateDays: 60,
		ReadyMinutes:  5,
		MemoryPercent: 90,
		Mail:          mail, Password: str("dummy-pw")}
	l.save(good)
	good.Password = nil
	l.save(good)
	if s, _ := l.Settings(t.Context()); s.Mail.Password != "dummy-pw" || s.Webhook != "http://hook.example/x" {
		t.Errorf("not kept: %+v", s)
	}
	for name, change := range map[string]func(*Change){
		"0 minutes":                      func(c *Change) { c.SilentMinutes = 0 },
		"1441 minutes":                   func(c *Change) { c.SilentMinutes = 1441 },
		"49 percent":                     func(c *Change) { c.DiskPercent = 49 },
		"100 percent":                    func(c *Change) { c.DiskPercent = 100 },
		"0 days":                         func(c *Change) { c.CertificateDays = 0 },
		"61 days":                        func(c *Change) { c.CertificateDays = 61 },
		"0 minutes of too few":           func(c *Change) { c.ReadyMinutes = 0 },
		"1441 minutes of too few":        func(c *Change) { c.ReadyMinutes = 1441 },
		"49 percent of memory":           func(c *Change) { c.MemoryPercent = 49 },
		"100 percent of memory":          func(c *Change) { c.MemoryPercent = 100 },
		"file as webhook":                func(c *Change) { c.Webhook = str("file:///etc/passwd") },
		"webhook without a host":         func(c *Change) { c.Webhook = str("https://") },
		"port":                           func(c *Change) { c.Mail.Port = 0 },
		"host":                           func(c *Change) { c.Mail.Host = "a b" },
		"security":                       func(c *Change) { c.Mail.Security = "" },
		"password in the clear":          func(c *Change) { c.Mail.Security, c.Password = NoTLS, str("x") },
		"no sender":                      func(c *Change) { c.Mail.From = "" },
		"nobody to send to":              func(c *Change) { c.Mail.To = nil },
		"a second header":                func(c *Change) { c.Mail.To = []string{"a@example.com\r\nBcc: b@example.com"} },
		"the password to another server": func(c *Change) { c.Mail.Host = "evil.example" },
		"the password to another port":   func(c *Change) { c.Mail.Port = 25 },
	} {
		c := good
		c.Mail.To = append([]string(nil), mail.To...)
		change(&c)
		before, _ := l.Settings(t.Context())
		if _, err := l.Save(t.Context(), c); !errors.As(err, new(ErrInvalid)) {
			t.Errorf("%s: %v", name, err)
		}
		if after, _ := l.Settings(t.Context()); !reflect.DeepEqual(before, after) {
			t.Errorf("%s: saved", name)
		}
	}
}

func TestWebhook(t *testing.T) {
	var got []Message
	status := 204
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m Message
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil || r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("%s %v", r.Method, err)
		}
		got = append(got, m)
		w.Header().Set("Location", "/again")
		w.WriteHeader(status)
	}))
	want := Message{ID: "x-started", Event: "started", Kind: NodeDisk, Target: "a", Detail: "full", StartedAt: time.Unix(100, 0).UTC(), At: time.Unix(100, 0).UTC()}
	set := Settings{Webhook: srv.URL + "/dummy-key"}
	if err := sendWebhook(t.Context(), set, want); err != nil || len(got) != 1 || got[0] != want {
		t.Errorf("%v %+v", err, got)
	}
	for _, status = range []int{302, 307, 400, 500} {
		if err := sendWebhook(t.Context(), set, want); err == nil {
			t.Errorf("%d counts as sent", status)
		}
	}
	if len(got) != 5 {
		t.Errorf("followed a redirect: %d requests", len(got))
	}
	srv.Close()
	if err := sendWebhook(t.Context(), set, want); err == nil || strings.Contains(err.Error(), "dummy-key") {
		t.Errorf("closed: %v", err)
	}
}

// mailServer is a mail server for one connection.
func mailServer(t *testing.T, security string, cert tls.Certificate) (port int, done chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	done = make(chan string, 1)
	cfg := &tls.Config{Certificates: []tls.Certificate{cert}}
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { conn.Close() }()
		if security == TLS {
			conn = tls.Server(conn, cfg)
		}
		r, all := bufio.NewReader(conn), ""
		say := func(s string) { _, _ = io.WriteString(conn, s+"\r\n") }
		say("220 test")
		secure := security == TLS
		for {
			line, err := r.ReadString('\n')
			if err != nil {
				done <- all
				return
			}
			all += line
			switch cmd := strings.ToUpper(strings.Fields(line + " x")[0]); {
			case cmd == "EHLO" && !secure && security == StartTLS:
				say("250-test\r\n250 STARTTLS")
			case cmd == "EHLO":
				say("250-test\r\n250 AUTH PLAIN")
			case cmd == "STARTTLS" && security != StartTLS:
				say("502 no")
			case cmd == "STARTTLS":
				say("220 go")
				conn, secure, all = tls.Server(conn, cfg), true, "[secure]"
				r = bufio.NewReader(conn)
			case cmd == "AUTH":
				say("235 ok")
			case cmd == "DATA":
				say("354 go")
				for {
					l, err := r.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					all += l
				}
				say("250 ok")
			case cmd == "QUIT":
				say("221 bye")
				done <- all
				return
			default:
				say("250 ok")
			}
		}
	}()
	return ln.Addr().(*net.TCPAddr).Port, done
}

func TestEmail(t *testing.T) {
	srv := httptest.NewUnstartedServer(nil) // for its certificate
	srv.StartTLS()
	defer srv.Close()
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	old := tlsConfig
	defer func() { tlsConfig = old }()
	trust := func(host string) *tls.Config { return &tls.Config{ServerName: host, RootCAs: pool} }
	m := Message{ID: "x-ended", Event: "ended", Kind: NodeSilent, Target: "worker-a", Detail: "The node reports again.", StartedAt: time.Unix(0, 0), At: time.Unix(60, 0)}
	for _, security := range []string{StartTLS, TLS, NoTLS} {
		tlsConfig = trust
		port, done := mailServer(t, security, srv.TLS.Certificates[0])
		set := Settings{Mail: Mail{Host: "127.0.0.1", Port: port, Security: security, From: "portal@example.com", To: []string{"a@example.com", "b@example.com"}}}
		if security != NoTLS {
			set.Mail.User, set.Mail.Password = "portal", "dummy-pw"
		}
		if err := sendEmail(t.Context(), set, m); err != nil {
			t.Fatalf("%s: %v", security, err)
		}
		got := <-done
		for _, want := range []string{"RCPT TO:<a@example.com>", "RCPT TO:<b@example.com>", "To: a@example.com, b@example.com\r\n",
			"Subject: Kontiner RESOLVED: Node worker-a stopped reporting\r\n", "Message-ID: <x-ended@example.com>\r\n", "The node reports again.", "Ended: 1970-01-01 00:01:00 UTC"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: no %q in %s", security, want, got)
			}
		}
		if strings.HasPrefix(got, "[secure]") != (security == StartTLS) || strings.Contains(got, "AUTH PLAIN") != (security != NoTLS) {
			t.Errorf("%s: %s", security, got)
		}

		// A certificate that is not trusted, or no TLS at all: nothing is sent.
		tlsConfig = old
		if security == NoTLS {
			set.Mail.Security, set.Mail.User, set.Mail.Password = StartTLS, "portal", "dummy-pw"
		}
		set.Mail.Port, done = mailServer(t, security, srv.TLS.Certificates[0])
		if err := sendEmail(t.Context(), set, m); err == nil {
			t.Errorf("%s: sent without protection", security)
		}
		if got := <-done; strings.Contains(got, "AUTH") || strings.Contains(got, "MAIL") {
			t.Errorf("%s: %s", security, got)
		}
	}
}
