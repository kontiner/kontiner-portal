package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

var errTest = errors.New("dial tcp 10.1.2.3:6443: refused")

func TestNodes(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	p := newPortal(t, fakeCluster{nodes: []sdk.Node{
		{Name: "w1", Arch: "amd64", LastHeartbeat: now, Address: "10.9.8.7", Labels: map[string]string{"zone": "secret-zone"},
			Allocatable:   sdk.Resources{CPUMillis: 2000, MemBytes: 4 << 30},
			FreeDiskBytes: 5e10, AgentVersion: "v0.1.50", Volumes: []string{"secret-volume"}},
		{Name: "w2", LastHeartbeat: now.Add(-time.Minute), Cordoned: true},
		{Name: "w3", LastHeartbeat: now, Fenced: true},
		{Name: "w4"}, // never reported
	}})
	for _, who := range []string{"viewer", "operator", "admin"} {
		body := p.want(p.signIn(who), "GET", "/api/nodes", "", 200)
		var list NodeList
		if err := json.Unmarshal([]byte(body), &list); err != nil || len(list.Items) != 4 {
			t.Fatalf("%s: %s %v", who, body, err)
		}
		for i, ready := range []bool{true, false, false, false} {
			if n := list.Items[i]; n.Ready != ready {
				t.Errorf("%s: %s ready %v", who, n.Name, n.Ready)
			}
		}
		if n := list.Items[0]; n.CPU.Allocatable != 2 || n.Disk.Free == nil || *n.Disk.Free != 5e10 || !n.LastHeartbeat.Equal(now) {
			t.Errorf("%s: %+v", who, n)
		}
		if strings.Contains(body, "secret") || strings.Contains(body, "10.9.8.7") || strings.Contains(body, "0001-01-01") || strings.Contains(body, "allocated") {
			t.Errorf("%s: %s", who, body)
		}
	}
	// Limited to some Boxes, or to none.
	for _, who := range []string{"shop-viewer", "shop-operator", "no-boxes"} {
		if body := p.want(p.signIn(who), "GET", "/api/nodes", "", 403); strings.Contains(body, "w1") {
			t.Errorf("%s: %s", who, body)
		}
	}
}

func TestNoNodes(t *testing.T) {
	t.Parallel()
	p := newPortal(t, fakeCluster{})
	if got := strings.TrimSpace(p.want(p.signIn("viewer"), "GET", "/api/nodes", "", 200)); got != `{"items":[]}` {
		t.Errorf("no nodes: %s", got)
	}
}

// A limit that is set while the page is open counts at once, and the page
// can learn of it from the session.
func TestNodesTakenAway(t *testing.T) {
	t.Parallel()
	p := newPortal(t, fakeCluster{})
	admin, c := p.signIn("admin"), p.signIn("viewer")
	p.want(c, "GET", "/api/nodes", "", 200)
	p.want(admin, "PUT", "/api/users/viewer", `{"role":"viewer","boxes":["shop"],"disabled":false}`, 204)
	p.want(c, "GET", "/api/nodes", "", 403)
	if got := p.want(c, "GET", "/api/session", "", 200); !strings.Contains(got, `"boxes":["shop"]`) {
		t.Errorf("session: %s", got)
	}
	p.want(admin, "PUT", "/api/users/viewer", `{"role":"viewer","boxes":null,"disabled":false}`, 204)
	p.want(c, "GET", "/api/nodes", "", 200)
}

func TestNodesClusterDown(t *testing.T) {
	t.Parallel()
	p := newPortal(t, fakeCluster{err: &sdk.TransportError{Err: errTest}})
	if got := p.want(p.signIn("viewer"), "GET", "/api/nodes", "", 502); strings.Contains(got, errTest.Error()) {
		t.Errorf("master down: %s", got)
	}
}

func TestNodeUsage(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	in := func(node, phase string, cpu float64, mem uint64) sdk.Instance {
		return sdk.Instance{Node: node, Phase: phase, Usage: &sdk.InstanceUsage{CPUCores: &cpu, MemoryBytes: &mem}}
	}
	node := func(name string, seen time.Time, u *sdk.NodeUsage) sdk.Node {
		return sdk.Node{Name: name, LastHeartbeat: seen, FreeDiskBytes: 300, Allocatable: sdk.Resources{CPUMillis: 3500, MemBytes: 600}, Usage: u}
	}
	host := func(cpu *float64, mem uint64, disk int64) *sdk.NodeUsage {
		return &sdk.NodeUsage{CPUCores: cpu, MemoryBytes: &mem, Capacity: sdk.Resources{CPUMillis: 4000, MemBytes: 800}, DiskBytes: disk}
	}
	stale := now.Add(-sdk.HeartbeatGrace - 5*time.Second)
	fenced := node("fenced", now, host(new(1.0), 500, 1000))
	fenced.Fenced = true
	c := fakeCluster{
		nodes: []sdk.Node{node("busy", now, host(new(2.5), 500, 1000)), node("idle", now, host(new(0.0), 100, 1000)),
			node("partial", now, host(new(1.0), 500, 1000)), node("first", now, host(nil, 500, 0)),
			node("older", now, nil), node("stale", stale, host(new(1.0), 500, 1000)), fenced, node("never", time.Time{}, nil)},
		instances: []sdk.Instance{in("busy", "Ready", 0.5, 100), in("busy", "Running", 1, 50), in("busy", "Failed", 9, 900),
			in("partial", "Ready", 0.25, 10), {Node: "partial", Phase: "Ready"}, {Node: "first", Phase: "Ready"},
			in("older", "Ready", 0.5, 100), {Node: "stale", Phase: "Ready"}, in("removed", "Ready", 1, 1)},
	}
	const size, room = `"capacity":4,"allocatable":3.5}`, `"capacity":800,"allocatable":600}`
	want := map[string]string{
		"busy":    `{"used":2.5,"instances":1.5,"partial":false,` + size + ` {"used":500,"instances":150,"partial":false,` + room + ` {"used":700,"free":300}`,
		"idle":    `{"used":0,"instances":0,"partial":false,` + size + ` {"used":100,"instances":0,"partial":false,` + room + ` {"used":700,"free":300}`,
		"partial": `{"used":1,"instances":0.25,"partial":true,` + size + ` {"used":500,"instances":10,"partial":true,` + room + ` {"used":700,"free":300}`,
		"first":   `{"partial":false,` + size + ` {"used":500,"partial":false,` + room + ` {}`,
		"older":   `{"instances":0.5,"partial":false,"allocatable":3.5} {"instances":100,"partial":false,"allocatable":600} {"free":300}`,
		"stale":   `{"partial":false,` + size + ` {"partial":false,` + room + ` {}`,
		"fenced":  `{"partial":false,` + size + ` {"partial":false,` + room + ` {}`,
		"never":   `{"partial":false,"allocatable":3.5} {"partial":false,"allocatable":600} {}`,
	}
	p := newPortal(t, c)
	var list NodeList
	if err := json.Unmarshal([]byte(p.want(p.signIn("viewer"), "GET", "/api/nodes", "", 200)), &list); err != nil || len(list.Items) != len(want) {
		t.Fatalf("%+v %v", list, err)
	}
	for _, n := range list.Items {
		cpu, _ := json.Marshal(n.CPU)
		memory, _ := json.Marshal(n.Memory)
		disk, _ := json.Marshal(n.Disk)
		if got := string(cpu) + " " + string(memory) + " " + string(disk); got != want[n.Name] {
			t.Errorf("%s: %s\nwant %s", n.Name, got, want[n.Name])
		}
	}
	for _, who := range []string{"shop-viewer", "shop-operator", "no-boxes"} {
		if body := p.want(p.signIn(who), "GET", "/api/nodes", "", 403); strings.Contains(body, "busy") {
			t.Errorf("%s: %s", who, body)
		}
	}
	// Without the instances, the page must not claim that they use nothing.
	c.instancesErr = &sdk.TransportError{Err: errTest}
	p = newPortal(t, c)
	p.want(p.signIn("viewer"), "GET", "/api/nodes", "", 502)
}

func TestInstancesOfANode(t *testing.T) {
	t.Parallel()
	in := func(node, box, workload, id, phase string, ready, stopping bool) sdk.Instance {
		return sdk.Instance{ID: id, Node: node, Box: box, Workload: workload, Phase: phase, Ready: ready, Stopping: stopping}
	}
	cluster := &fakeCluster{
		cronJobs: []sdk.CronJob{{Box: "shop", Name: "nightly"}},
		instances: []sdk.Instance{
			in("w1", "shop", "web", "b", "Ready", true, false), in("w1", "shop", "nightly", "c", "Running", false, false),
			in("w1", "blog", "nightly", "z", "Running", false, true), // a workload of another Box
			in("w1", "shop", "nightly", "old", "Succeeded", false, false), in("w1", "shop", "web", "dead", "Failed", false, false),
			in("w1", "shop", "web", "gone", "Stopped", false, true), in("w2", "shop", "web", "other", "Ready", true, false),
		},
	}
	p := newPortal(t, cluster)
	c := p.signIn("viewer")
	get := func(path string) (out string) {
		t.Helper()
		return strings.TrimSpace(p.want(c, "GET", "/api/nodes/"+path, "", 200))
	}
	if got, want := get("w1/instances"), `{"items":[{"id":"z","box":"blog","workload":"nightly","phase":"Running","ready":false,"stopping":true},`+
		`{"id":"b","box":"shop","workload":"web","phase":"Ready","ready":true,"stopping":false},`+
		`{"id":"c","box":"shop","cronJob":"nightly","phase":"Running","ready":false,"stopping":false}],"total":3,"page":1,"pageSize":50}`; got != want {
		t.Errorf("%s\nwant %s", got, want)
	}
	if got := get("w2/instances"); !strings.Contains(got, `"id":"other"`) || !strings.Contains(got, `"total":1,`) {
		t.Errorf("w2: %s", got)
	}
	// One moves to w2, and one stops.
	cluster.instances[0].Node, cluster.instances[1].Phase = "w2", "Failed"
	if got := get("w1/instances"); !strings.Contains(got, `"total":1,`) || !strings.Contains(got, `"id":"z"`) {
		t.Errorf("w1 later: %s", got)
	}
	if got := get("w2/instances"); !strings.Contains(got, `"total":2,`) || !strings.Contains(got, `"id":"b"`) {
		t.Errorf("w2 later: %s", got)
	}
	if got := get("empty/instances?page=3"); got != `{"items":[],"total":0,"page":1,"pageSize":50}` {
		t.Errorf("empty: %s", got)
	}
	for i := range 51 {
		cluster.instances = append(cluster.instances, in("w3", "shop", "web", fmt.Sprintf("i%02d", i), "Ready", true, false))
	}
	if got := get("w3/instances?page=2"); !strings.HasPrefix(got, `{"items":[{"id":"i50",`) || !strings.HasSuffix(got, `],"total":51,"page":2,"pageSize":50}`) {
		t.Errorf("page 2: %s", got)
	}
	p.want(c, "GET", "/api/nodes/w1/instances?page=0", "", 400)
	p.want(p.browser(), "GET", "/api/nodes/w1/instances", "", 401)
	for _, who := range []string{"shop-viewer", "no-boxes"} {
		if got := p.want(p.signIn(who), "GET", "/api/nodes/w1/instances", "", 403); strings.Contains(got, "shop") {
			t.Errorf("%s: %s", who, got)
		}
	}
	cluster.instancesErr = &sdk.TransportError{Err: errTest}
	p.want(c, "GET", "/api/nodes/w1/instances", "", 502)
}
