package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

// logCluster answers Logs as a worker does: the newest lines that are not
// older than Since, by a clock that is skew ahead of the portal's.
type logCluster struct {
	detailCluster
	mu    sync.Mutex
	skew  time.Duration
	lines []sdk.LogLine
	logs  *sdk.Logs // answered as it is, when set
	err   error
	asked []sdk.LogOptions
}

func (c *logCluster) Logs(_ context.Context, o sdk.LogOptions) (*sdk.Logs, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.asked = append(c.asked, o)
	if c.err != nil || c.logs != nil {
		return c.logs, c.err
	}
	var out []sdk.LogLine
	for _, l := range c.lines {
		if o.Since == 0 || !l.Time.Before(time.Now().Add(c.skew-o.Since)) {
			out = append(out, l)
		}
	}
	return &sdk.Logs{Instances: []string{o.Instance}, Lines: out[max(0, len(out)-o.Limit):]}, nil
}

// write adds lines with one time.
func (c *logCluster) write(at time.Time, texts ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, s := range texts {
		c.lines = append(c.lines, sdk.LogLine{Instance: "a", Time: at, Stream: "stdout", Text: s})
	}
}

const logPath = "/api/boxes/shop/instances/a/logs"

func texts(p LogPage) string {
	var s []string
	for _, l := range p.Lines {
		s = append(s, l.Text)
	}
	return strings.Join(s, " ")
}

func TestLogsShowEveryLineOnce(t *testing.T) {
	t.Parallel()
	for _, skew := range []time.Duration{0, time.Hour, -time.Hour} {
		cluster := &logCluster{skew: skew}
		p := newPortal(t, cluster)
		c := p.signIn("shop-viewer")
		cursor := ""
		next := func(want string) {
			t.Helper()
			var page LogPage
			if err := json.Unmarshal([]byte(p.want(c, "GET", logPath+"?cursor="+url.QueryEscape(cursor), "", 200)), &page); err != nil {
				t.Fatal(err)
			}
			if page.Lines == nil || page.Gap || texts(page) != want {
				t.Errorf("clock %v ahead: got %q (gap %v), want %q", skew, texts(page), page.Gap, want)
			}
			cursor = page.Cursor
		}
		now := time.Now().Add(skew)
		next("") // an empty log
		next("")
		cluster.write(now, "one", "same", "same") // twice on purpose
		next("one same same")
		next("")
		cluster.write(now, "same") // again, with the same time
		next("same")
		cluster.write(now.Add(time.Millisecond), "same")
		cluster.write(now.Add(2*time.Millisecond), "two")
		next("same two")
		next("")
		for _, o := range cluster.asked[1:] {
			if o.Since < logOverlap || o.Since > logOverlap+10*time.Second || o.Instance != "a" {
				t.Errorf("asked for %+v", o)
			}
		}
	}
}

func TestLogsGap(t *testing.T) {
	t.Parallel()
	at := func(i int) time.Time { return time.Unix(1000, int64(i)) }
	lines := func(from, to int) *sdk.Logs {
		l := &sdk.Logs{}
		for i := from; i < to; i++ {
			l.Lines = append(l.Lines, sdk.LogLine{Time: at(i), Text: fmt.Sprint(i)})
		}
		return l
	}
	c := logCursor{asked: at(0), last: at(10), same: 1}
	for _, x := range []struct {
		name string
		logs *sdk.Logs
		gap  bool
		want string
	}{
		{"fits", lines(9, 13), false, "11 12"},
		{"full, but overlaps", lines(8, 13), false, "11 12"},
		{"full, without overlap", lines(20, 25), true, "20 21 22 23 24"},
		{"cut by the worker", &sdk.Logs{Truncated: true, Lines: lines(20, 21).Lines}, true, "20"},
	} {
		if p := c.next(x.logs, 5, at(0)); p.Gap != x.gap || texts(p) != x.want {
			t.Errorf("%s: %q gap %v", x.name, texts(p), p.Gap)
		}
	}
	// The first answer always starts somewhere: that is no gap.
	if p := (logCursor{}).next(lines(0, 5), 5, at(0)); p.Gap || len(p.Lines) != 5 {
		t.Errorf("first: %+v", p)
	}
}

func TestLogsKeepToTheBox(t *testing.T) {
	t.Parallel()
	cluster := &logCluster{}
	cluster.write(time.Now(), "dummy-line")
	p := newPortal(t, cluster)
	for _, who := range []string{"viewer", "operator", "admin", "shop-viewer", "shop-operator"} {
		if got := p.want(p.signIn(who), "GET", logPath, "", 200); !strings.Contains(got, "dummy-line") {
			t.Errorf("%s: %s", who, got)
		}
	}
	p.want(p.browser(), "GET", logPath, "", 401)
	cluster.asked = nil
	// a is an instance of shop, and no other Box gives its logs.
	c := p.signIn("shop-viewer")
	missing := p.want(c, "GET", "/api/boxes/ghost", "", 404)
	for _, path := range []string{"/api/boxes/billing/instances/a/logs", "/api/boxes/ghost/instances/a/logs"} {
		if got := p.want(c, "GET", path, "", 404); got != missing {
			t.Errorf("%s: %s", path, got)
		}
	}
	p.want(p.signIn("no-boxes"), "GET", logPath, "", 404)
	p.want(p.signIn("viewer"), "GET", "/api/boxes/billing/instances/a/logs", "", 404)
	p.want(c, "GET", "/api/boxes/shop/instances/billing-1/logs", "", 404)
	if len(cluster.asked) != 0 {
		t.Errorf("the cluster was asked for %+v", cluster.asked)
	}
}

func TestLogsTakenAway(t *testing.T) {
	t.Parallel()
	cluster := &logCluster{}
	p := newPortal(t, cluster)
	admin, c := p.signIn("admin"), p.signIn("shop-viewer")
	var page LogPage
	if err := json.Unmarshal([]byte(p.want(c, "GET", logPath, "", 200)), &page); err != nil {
		t.Fatal(err)
	}
	p.want(admin, "PUT", "/api/users/shop-viewer", `{"role":"viewer","boxes":["billing"],"disabled":false}`, 204)
	cluster.write(time.Now(), "dummy-later-line")
	if got := p.want(c, "GET", logPath+"?cursor="+page.Cursor, "", 404); strings.Contains(got, "dummy") {
		t.Errorf("after the change: %s", got)
	}
}

func TestLogsProblems(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		cluster *logCluster
		status  int
		code    string
	}{
		{&logCluster{err: &sdk.APIError{Status: 404, Code: "not_found"}}, 404, "not_found"}, // gone since the Box was read
		{&logCluster{err: &sdk.TransportError{Err: errors.New("dial tcp 10.1.2.3:6443")}}, 502, "cluster_unreachable"},
		{&logCluster{logs: &sdk.Logs{Errors: []sdk.LogError{{Instance: "a", Node: "w1", Message: "open /var/lib/10.1.2.3"}}}}, 502, "logs_unavailable"},
	} {
		p := newPortal(t, x.cluster)
		got := p.want(p.signIn("viewer"), "GET", logPath, "", x.status)
		if !strings.Contains(got, `"`+x.code+`"`) || strings.Contains(got, "10.1.2.3") {
			t.Errorf("%s: %s", x.code, got)
		}
	}
	p := newPortal(t, &logCluster{})
	c := p.signIn("viewer")
	for _, cursor := range []string{"x", "1.2", "1.2.x", "-1.2.3", "1.2.-3", "1.2.3.4", "99999999999999999999.1.1"} {
		p.want(c, "GET", logPath+"?cursor="+cursor, "", 400)
	}
	p.want(c, "GET", logPath+"?cursor=0.0.0", "", 200) // very old: asks for the most that Kontiner takes
}
