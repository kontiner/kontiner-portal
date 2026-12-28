package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

const mib = 1 << 20

// limitsCluster has the workload web with limits, and nodes.
type limitsCluster struct {
	*changingCluster
	web     sdk.Workload
	patches []string
	nodes   []sdk.Node
	nodeErr error
	lists   int
}

func newLimits() *limitsCluster {
	usage := func(cpu float64, memory uint64) *sdk.InstanceUsage {
		return &sdk.InstanceUsage{CPUCores: &cpu, MemoryBytes: &memory}
	}
	return &limitsCluster{changingCluster: newChanging(), web: sdk.Workload{Name: "web", Image: "registry.example/web:1", Replicas: 2, ScalingMode: sdk.ScalingManual,
		Requests: sdk.Resources{CPUMillis: 100, MemBytes: 64 * mib}, Limits: sdk.Resources{MemBytes: 128 * mib}, PIDs: 128,
		Instances: []sdk.Instance{{ID: "a", Node: "secret-w1", Usage: usage(0.5, 10*mib)}, {ID: "b", Node: "secret-w1", Usage: usage(0.25, 40*mib)}, {ID: "c", Node: "secret-w1"}}},
		nodes: []sdk.Node{{Name: "secret-w1", LastHeartbeat: time.Now(), Allocatable: sdk.Resources{CPUMillis: 1000, MemBytes: 1024 * mib}, Allocated: sdk.Resources{CPUMillis: 700, MemBytes: 512 * mib}}}}
}

func (c *limitsCluster) GetBox(ctx context.Context, name string) (*sdk.Box, error) {
	b, err := c.changingCluster.GetBox(ctx, name)
	if err == nil {
		b.Workloads = []sdk.Workload{c.web, {Name: "agent", Plugin: "vault"}}
	}
	return b, err
}

func (c *limitsCluster) ListNodes(context.Context) ([]sdk.Node, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.lists++
	return c.nodes, c.nodeErr
}

func (c *limitsCluster) PatchWorkload(ctx context.Context, box, workload string, patch any, o sdk.PatchOptions) (*sdk.Result, error) {
	raw, _ := json.Marshal(patch)
	c.set(func() { c.patches = append(c.patches, fmt.Sprintf("%s/%s %s", box, workload, raw)) })
	return c.changingCluster.SetImage(ctx, box, workload, "limits", o) // the same from here
}

const limitsWeb = "/api/boxes/shop/workloads/web/limits"

func limitsLog(t *testing.T, p *portal) []string {
	t.Helper()
	entries, err := p.cfg.Log.List(t.Context(), 100, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range slices.Backward(entries) {
		if e.Action == "change limits" {
			out = append(out, e.User+" "+e.Target+" "+e.Result)
		}
	}
	return out
}

func TestGetLimits(t *testing.T) {
	t.Parallel()
	const want = `{"cpuRequest":100,"cpuLimit":0,"memoryRequest":67108864,"memoryLimit":134217728,"pids":128,"revision":4,"replicas":2,"volumes":false,"scaling":"manual","used":{"cpu":0.5,"memory":41943040},"peak":%s}`
	p := newPortal(t, newLimits())
	for _, who := range []string{"operator", "admin", "shop-operator"} {
		if got := strings.TrimSpace(p.want(p.signIn(who), "GET", limitsWeb, "", 200)); got != fmt.Sprintf(want, "{}") {
			t.Errorf("%s: %s", who, got)
		}
	}
	prom := &fakeProm{status: 200, body: `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"what":"cpu"},"values":[[END,"1.5"]]},{"metric":{"what":"memory"},"values":[[END,"5e7"]]}]}}`}
	srv := httptest.NewServer(prom)
	defer srv.Close()
	c := newLimits()
	p = withHistory(t, c, srv.URL)
	if got := strings.TrimSpace(p.want(p.signIn("operator"), "GET", limitsWeb, "", 200)); got != fmt.Sprintf(want, `{"cpu":1.5,"memory":50000000}`) {
		t.Errorf("with Prometheus: %s", got)
	}
	if q := prom.asked(); len(q) != 1 || !strings.Contains(q[0], `max(max_over_time(kontiner_instance_memory_bytes{job="kontiner",box="shop",workload="web"}[7d]))`) {
		t.Errorf("asked %q", q)
	}
	prom.set(500, "10.1.2.3") // the form works without the peak
	if got := strings.TrimSpace(p.want(p.signIn("operator"), "GET", limitsWeb, "", 200)); got != fmt.Sprintf(want, "{}") {
		t.Errorf("without Prometheus: %s", got)
	}
	c.web.Volumes, c.web.ScalingMode, c.web.Instances = []string{"data"}, "", nil
	if got := p.want(p.signIn("operator"), "GET", limitsWeb, "", 200); !strings.Contains(got, `"volumes":true,"scaling":"","used":{}`) {
		t.Errorf("volumes, older master: %s", got)
	}
}

func TestSetLimits(t *testing.T) {
	t.Parallel()
	for _, x := range []struct{ limits, patch, log string }{
		{`"cpuRequest":250,"cpuLimit":0,"memoryRequest":67108864,"memoryLimit":134217728,"pids":128`,
			`{"resources":{"requests":{"cpu":"250m"}}}`, "CPU request 100m -> 250m"},
		{`"cpuRequest":100,"cpuLimit":2000,"memoryRequest":134217728,"memoryLimit":1073741824,"pids":64`,
			`{"resources":{"limits":{"cpu":"2000m","memory":"1Gi","pids":64},"requests":{"memory":"128Mi"}}}`,
			"CPU limit none -> 2000m, RAM request 64Mi -> 128Mi, RAM limit 128Mi -> 1Gi, process limit 128 -> 64"},
		{`"cpuRequest":100,"cpuLimit":0,"memoryRequest":100000000,"memoryLimit":0,"pids":0`, // nil removes a limit
			`{"resources":{"limits":{"memory":null,"pids":null},"requests":{"memory":"100000000"}}}`,
			"RAM request 64Mi -> 100000000, RAM limit 128Mi -> none, process limit 128 -> none"},
	} {
		for phase, result := range map[string]string{sdk.PhaseSucceeded: "succeeded", sdk.PhaseFailed: "failed"} {
			cluster := newLimits()
			p := newPortal(t, cluster)
			go Follow(t.Context(), cluster, p.cfg.Log, 5*time.Millisecond)
			if got := strings.TrimSpace(p.want(p.signIn("shop-operator"), "POST", limitsWeb, `{`+x.limits+`,"revision":4}`, 202)); got != `{"operation":"op-5"}` {
				t.Error(got)
			}
			if want := []string{"shop/web " + x.patch}; !slices.Equal(cluster.patches, want) || !slices.Equal(cluster.calls, []string{"shop/web limits if 4"}) {
				t.Errorf("the master got %q %q, want %q", cluster.patches, cluster.calls, want)
			}
			cluster.set(func() { cluster.operations["op-5"].Phase = phase })
			want := []string{"shop-operator shop/web started: " + x.log, "shop-operator shop/web " + result + ": " + x.log}
			for range 200 {
				if slices.Equal(limitsLog(t, p), want) {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if got := limitsLog(t, p); !slices.Equal(got, want) {
				t.Errorf("log %q, want %q", got, want)
			}
		}
	}
}

func TestSetLimitsConflict(t *testing.T) {
	t.Parallel()
	cluster := newLimits()
	p := newPortal(t, cluster)
	c := p.signIn("operator")
	const body = `{"cpuRequest":%d,"cpuLimit":0,"memoryRequest":67108864,"memoryLimit":134217728,"pids":128,"revision":%d}`
	for _, cpu := range []int{100, 200} { // also the same limits as now
		if got := code(t, p.want(c, "POST", limitsWeb, fmt.Sprintf(body, cpu, 3), 409)); got != "box_changed" {
			t.Error(got)
		}
	}
	if len(cluster.patches) != 0 {
		t.Errorf("the master got %q", cluster.patches)
	}
	cluster.set(func() { cluster.race = func() { cluster.revision = 5 } }) // faster by a moment
	if got := code(t, p.want(c, "POST", limitsWeb, fmt.Sprintf(body, 200, 4), 409)); got != "box_changed" {
		t.Error(got)
	}
	if len(cluster.operations) != 1 { // op-billing
		t.Errorf("operations: %v", cluster.operations)
	}
}

func TestSetLimitsInvalid(t *testing.T) {
	t.Parallel()
	cluster := newLimits()
	p := newPortal(t, cluster)
	c := p.signIn("operator")
	for _, l := range []Limits{
		{100, 0, 64 * mib, 128 * mib, 128}, // as it is
		{0, 0, 64 * mib, 0, 0}, {-1, 0, 64 * mib, 0, 0}, {maxCPU + 1, 0, 64 * mib, 0, 0}, {100, 0, 0, 0, 0}, {100, 0, -1, 0, 0}, {100, 0, maxMemory + 1, 0, 0},
		{100, 99, 64 * mib, 0, 0}, {100, -1, 64 * mib, 0, 0}, {100, maxCPU + 1, 64 * mib, 0, 0},
		{100, 0, 64 * mib, 64*mib - 1, 0}, {100, 0, 64 * mib, -1, 0}, {100, 0, 64 * mib, maxMemory + 1, 0},
		{100, 0, 64 * mib, 0, -1}, {100, 0, 64 * mib, 0, maxPIDs + 1},
	} {
		raw, _ := json.Marshal(LimitsRequest{l, 4})
		p.want(c, "POST", limitsWeb, string(raw), 400)
	}
	for _, body := range []string{``, `{}`, `{"cpuRequest":200,"memoryRequest":1}`, `{"cpuRequest":200,"memoryRequest":1,"revision":4,"image":"x"}`} {
		p.want(c, "POST", limitsWeb, body, 400)
	}
	if len(cluster.patches) != 0 || len(limitsLog(t, p)) != 0 {
		t.Errorf("the master got %q", cluster.patches)
	}
}

func TestLimitsNotAllowed(t *testing.T) {
	t.Parallel()
	cluster := newLimits()
	p := newPortal(t, cluster)
	const body = `{"cpuRequest":200,"cpuLimit":0,"memoryRequest":67108864,"memoryLimit":0,"pids":0,"revision":4}`
	const query = "/room?cpu=100&memory=1000"
	for _, x := range []struct {
		who, workload          string
		status, get, roomCheck int
	}{
		{"viewer", "shop/workloads/web", 403, 403, 403}, {"shop-viewer", "shop/workloads/web", 403, 403, 403}, {"new-admin", "shop/workloads/web", 403, 403, 403},
		{"shop-operator", "billing/workloads/web", 404, 404, 404}, {"operator", "ghost/workloads/web", 404, 404, 404}, {"operator", "shop/workloads/ghost", 404, 404, 404},
		{"operator", "portal/workloads/web", 403, 200, 403}, {"operator", "plugin-vault/workloads/web", 403, 200, 403}, {"admin", "plugin-vault/workloads/web", 403, 200, 403},
		{"operator", "shop/workloads/agent", 202, 200, 403}, // the master refuses the change itself
	} {
		c := p.signIn(x.who)
		p.want(c, "POST", "/api/boxes/"+x.workload+"/limits", body, x.status)
		p.want(c, "GET", "/api/boxes/"+x.workload+"/limits", "", x.get)
		if got := p.want(c, "GET", "/api/boxes/"+x.workload+query, "", x.roomCheck); strings.Contains(got, `"room"`) {
			t.Errorf("%s, %s: %s", x.who, x.workload, got)
		}
	}
	for _, path := range []string{limitsWeb, "/api/boxes/shop/workloads/web" + query} {
		p.want(p.browser(), "GET", path, "", 401)
	}
	if cluster.lists != 0 {
		t.Errorf("%d lists of nodes", cluster.lists)
	}
}

func TestRoom(t *testing.T) {
	t.Parallel()
	const path = "/api/boxes/shop/workloads/web/room?cpu=%d&memory=%d"
	cluster := newLimits()
	p := newPortal(t, cluster)
	c := p.signIn("shop-operator")
	for _, x := range []struct {
		cpu, memory int64
		want        string
	}{{100, 64 * mib, "yes"}, {10000, 64 * mib, "no"}, {100, 10000 * mib, "no"}} {
		// The whole answer: nothing about nodes is in it.
		if got := strings.TrimSpace(p.want(c, "GET", fmt.Sprintf(path, x.cpu, x.memory), "", 200)); got != `{"room":"`+x.want+`"}` {
			t.Errorf("%+v: %s", x, got)
		}
	}
	if cluster.lists != 1 {
		t.Errorf("%d lists of nodes for three checks at once", cluster.lists)
	}
	for _, query := range []string{"", "?cpu=1", "?memory=1", "?cpu=x&memory=1", "?cpu=0&memory=1", "?cpu=1&memory=0", "?cpu=-1&memory=1", "?cpu=1&memory=9223372036854775807"} {
		p.want(c, "GET", "/api/boxes/shop/workloads/web/room"+query, "", 400)
	}
	for range checksPerMinute - 3 {
		p.want(c, "GET", fmt.Sprintf(path, 100, mib), "", 200)
	}
	if got := code(t, p.want(c, "GET", fmt.Sprintf(path, 100, mib), "", 429)); got != "too_many_checks" {
		t.Error(got)
	}
	p.want(p.signIn("operator"), "GET", fmt.Sprintf(path, 100, mib), "", 200) // another user

	cluster = newLimits()
	cluster.nodeErr = &sdk.TransportError{Err: errors.New("dial secret-w1 10.1.2.3")}
	p = newPortal(t, cluster)
	if got := strings.TrimSpace(p.want(p.signIn("operator"), "GET", fmt.Sprintf(path, 100, mib), "", 200)); got != `{"room":"unknown"}` {
		t.Errorf("the master is down: %s", got)
	}
}

func TestChecks(t *testing.T) {
	var c checks
	now := time.Now()
	for i := range checksPerMinute {
		if !c.allow("a", now.Add(time.Duration(i)*time.Second)) {
			t.Fatalf("check %d", i)
		}
	}
	if c.allow("a", now.Add(59*time.Second)) || !c.allow("b", now) || !c.allow("a", now.Add(time.Minute)) || c.allow("a", now.Add(time.Minute)) {
		t.Error("not a minute per user")
	}
	cluster := newLimits()
	for _, x := range []struct {
		after time.Duration
		lists int
	}{{0, 1}, {nodesFor - 1, 1}, {nodesFor, 2}} {
		if _, err := c.nodes(t.Context(), cluster, now.Add(x.after)); err != nil || cluster.lists != x.lists {
			t.Errorf("after %s: %d lists, %v", x.after, cluster.lists, err)
		}
	}
}

func TestRoomFor(t *testing.T) {
	now := time.Now()
	// node has free thousandths of a core and MiB, of 1000 each.
	node := func(name string, cpu, memory int64, change ...func(*sdk.Node)) sdk.Node {
		n := sdk.Node{Name: name, LastHeartbeat: now, Allocatable: sdk.Resources{CPUMillis: 1000, MemBytes: 1000 * mib}, Allocated: sdk.Resources{CPUMillis: 1000 - cpu, MemBytes: (1000 - memory) * mib}}
		for _, f := range change {
			f(&n)
		}
		return n
	}
	web := func(replicas int, on ...string) sdk.Workload {
		w := sdk.Workload{Replicas: replicas, Requests: sdk.Resources{CPUMillis: 100, MemBytes: 100 * mib}}
		for _, n := range on {
			w.Instances = append(w.Instances, sdk.Instance{Node: n})
		}
		return w
	}
	data := web(1, "a")
	data.Volumes = []string{"data"}
	has := func(n *sdk.Node) { n.Volumes = []string{"data"} }
	for name, x := range map[string]struct {
		nodes       []sdk.Node
		wl          sdk.Workload
		cpu, memory int64
		want        string
	}{
		"room":                       {[]sdk.Node{node("a", 500, 500)}, web(2, "a", "a"), 200, 200, "yes"},
		"exactly":                    {[]sdk.Node{node("a", 200, 200)}, web(2, "a", "a"), 200, 200, "yes"},
		"too little CPU":             {[]sdk.Node{node("a", 199, 900)}, web(2, "a", "a"), 200, 200, "no"},
		"too little RAM":             {[]sdk.Node{node("a", 900, 199)}, web(2, "a", "a"), 200, 200, "no"},
		"on two nodes":               {[]sdk.Node{node("a", 200, 200), node("b", 200, 200)}, web(2), 200, 200, "yes"},
		"not one split over two":     {[]sdk.Node{node("a", 100, 100), node("b", 100, 100)}, web(1), 200, 200, "no"},
		"only in place of the old":   {[]sdk.Node{node("a", 100, 100)}, web(1, "a"), 200, 200, "unknown"},
		"with volumes, that is fine": {[]sdk.Node{node("a", 100, 100, has)}, data, 200, 200, "yes"},
		"the volume is elsewhere":    {[]sdk.Node{node("a", 0, 0, has), node("b", 900, 900)}, data, 200, 200, "no"},
		"no replicas":                {[]sdk.Node{node("a", 200, 200)}, web(0), 200, 200, "yes"},
		"no replicas, too large":     {[]sdk.Node{node("a", 199, 200)}, web(0), 200, 200, "no"},
		"cordoned":                   {[]sdk.Node{node("a", 900, 900, func(n *sdk.Node) { n.Cordoned = true })}, web(1), 200, 200, "no"},
		"draining":                   {[]sdk.Node{node("a", 900, 900, func(n *sdk.Node) { n.Draining = true })}, web(1), 200, 200, "no"},
		"fenced":                     {[]sdk.Node{node("a", 900, 900, func(n *sdk.Node) { n.Fenced = true })}, web(1), 200, 200, "no"},
		"disk pressure":              {[]sdk.Node{node("a", 900, 900, func(n *sdk.Node) { n.DiskPressure = true })}, web(1), 200, 200, "no"},
		"silent":                     {[]sdk.Node{node("a", 900, 900, func(n *sdk.Node) { n.LastHeartbeat = now.Add(-time.Hour) })}, web(1), 200, 200, "no"},
		"only Kontiner's own":        {[]sdk.Node{node(systemWorker, 900, 900)}, web(1), 200, 200, "no"},
		"no nodes":                   {nil, web(1), 200, 200, "unknown"},
		"an older master":            {[]sdk.Node{node("a", 1000, 1000)}, web(1, "a"), 200, 200, "unknown"},
		"overcommitted":              {[]sdk.Node{node("a", -500, -500), node("b", 200, 200)}, web(1), 200, 200, "yes"},
	} {
		if got := roomFor(x.nodes, &x.wl, sdk.Resources{CPUMillis: x.cpu, MemBytes: x.memory * mib}, now); got != x.want {
			t.Errorf("%s: %s, want %s", name, got, x.want)
		}
	}
}
