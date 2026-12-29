package api

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/savana-id/kontiner/sdk"
)

func TestWorkloadUsage(t *testing.T) {
	t.Parallel()
	in := func(phase string, cpu float64, mem uint64) sdk.Instance {
		return sdk.Instance{Phase: phase, Usage: &sdk.InstanceUsage{CPUCores: &cpu, MemoryBytes: &mem}}
	}
	old := sdk.Instance{Phase: "Ready", Usage: &sdk.InstanceUsage{}} // its last report is too old
	limits := sdk.Resources{CPUMillis: 500, MemBytes: 300}
	for name, c := range map[string]struct {
		replicas    int
		limits      sdk.Resources
		instances   []sdk.Instance
		cpu, memory string
	}{
		"every instance known": {2, limits, []sdk.Instance{in("Ready", 0.25, 70), in("Running", 0, 0)},
			`{"used":0.25,"partial":false,"requested":0.2,"limit":1}`, `{"used":70,"partial":false,"requested":200,"limit":600}`},
		"no limits": {2, sdk.Resources{}, []sdk.Instance{in("Ready", 0.25, 70), in("Ready", 0.25, 70)},
			`{"used":0.5,"partial":false,"requested":0.2}`, `{"used":140,"partial":false,"requested":200,"limit":200}`},
		"an old report": {2, limits, []sdk.Instance{in("Ready", 0.25, 70), old},
			`{"used":0.25,"partial":true,"requested":0.2,"limit":1}`, `{"used":70,"partial":true,"requested":200,"limit":600}`},
		"only old reports": {1, limits, []sdk.Instance{old},
			`{"partial":false,"requested":0.1,"limit":0.5}`, `{"partial":false,"requested":100,"limit":300}`},
		"an older master": {1, limits, []sdk.Instance{{Phase: "Ready"}},
			`{"partial":false,"requested":0.1,"limit":0.5}`, `{"partial":false,"requested":100,"limit":300}`},
		"no CPU rate yet": {1, limits, []sdk.Instance{{Phase: "Ready", Usage: &sdk.InstanceUsage{MemoryBytes: new(uint64(70))}}},
			`{"partial":false,"requested":0.1,"limit":0.5}`, `{"used":70,"partial":false,"requested":100,"limit":300}`},
		"no replicas": {0, limits, nil,
			`{"used":0,"partial":false,"requested":0,"limit":0}`, `{"used":0,"partial":false,"requested":0,"limit":0}`},
		"scaled to 0, one still stopping": {0, limits, []sdk.Instance{{Phase: "Ready", Stopping: true, Usage: &sdk.InstanceUsage{}}},
			`{"partial":false,"requested":0,"limit":0}`, `{"partial":false,"requested":0,"limit":0}`},
		"none placed yet": {1, limits, nil,
			`{"used":0,"partial":false,"requested":0.1,"limit":0.5}`, `{"used":0,"partial":false,"requested":100,"limit":300}`},
		"one failed": {2, limits, []sdk.Instance{in("Ready", 0.25, 70), {Phase: "Failed", Usage: &sdk.InstanceUsage{}}},
			`{"used":0.25,"partial":false,"requested":0.2,"limit":1}`, `{"used":70,"partial":false,"requested":200,"limit":600}`},
	} {
		cpu, memory := usage(sdk.Workload{Replicas: c.replicas, Requests: sdk.Resources{CPUMillis: 100, MemBytes: 100}, Limits: c.limits, Instances: c.instances})
		for _, x := range []struct {
			what string
			got  Usage
			want string
		}{{"CPU", cpu, c.cpu}, {"memory", memory, c.memory}} {
			if raw, _ := json.Marshal(x.got); string(raw) != x.want {
				t.Errorf("%s, %s: %s, want %s", name, x.what, raw, x.want)
			}
		}
	}
}

// The Boxes page and a Box's own page add up the same workloads, and show
// the same.
func TestBoxUsage(t *testing.T) {
	t.Parallel()
	in := func(box, workload, phase string, cpu float64, mem uint64) sdk.Instance {
		return sdk.Instance{Box: box, Workload: workload, Phase: phase, Usage: &sdk.InstanceUsage{CPUCores: &cpu, MemoryBytes: &mem}}
	}
	old := func(box, workload string) sdk.Instance {
		return sdk.Instance{Box: box, Workload: workload, Phase: "Ready", Usage: &sdk.InstanceUsage{}}
	}
	wl := func(box, name string, replicas int, limits sdk.Resources) sdk.WorkloadSummary {
		return sdk.WorkloadSummary{Box: box, Name: name, Replicas: replicas, Requests: sdk.Resources{CPUMillis: 100, MemBytes: 100}, Limits: limits}
	}
	limits := sdk.Resources{CPUMillis: 500, MemBytes: 300}
	cluster := fakeCluster{
		workloads: []sdk.WorkloadSummary{wl("full", "web", 2, limits), wl("full", "db", 1, limits), wl("full", "off", 0, sdk.Resources{}),
			wl("free", "web", 1, limits), wl("free", "db", 1, sdk.Resources{}), wl("partial", "web", 1, limits), wl("partial", "db", 1, limits),
			wl("stale", "web", 1, limits), {Box: "older", Name: "web", Replicas: 1}, wl("gone", "web", 1, limits)},
		instances: []sdk.Instance{in("full", "web", "Ready", 0.25, 70), in("full", "web", "Ready", 0, 0), in("full", "db", "Ready", 1, 30),
			in("full", "nightly", "Running", 9, 9000), // a CronJob's run
			in("free", "web", "Ready", 0.5, 1), in("free", "db", "Ready", 0.5, 1),
			in("partial", "web", "Ready", 0.5, 1), old("partial", "db"), old("stale", "web"), {Box: "older", Workload: "web", Phase: "Ready"},
			in("gone", "web", "Ready", 1, 1)},
	}
	want := map[string]string{
		"empty":   `{"used":0,"partial":false,"requested":0,"limit":0} {"used":0,"partial":false,"requested":0,"limit":0}`,
		"full":    `{"used":1.25,"partial":false,"requested":0.3,"limit":1.5} {"used":100,"partial":false,"requested":300,"limit":900}`,
		"free":    `{"used":1,"partial":false,"requested":0.2} {"used":2,"partial":false,"requested":200,"limit":400}`,
		"partial": `{"used":0.5,"partial":true,"requested":0.2,"limit":1} {"used":1,"partial":true,"requested":200,"limit":600}`,
		"stale":   `{"partial":false,"requested":0.1,"limit":0.5} {"partial":false,"requested":100,"limit":300}`,
		"older":   `{"partial":false} {"partial":false}`,
	}
	for name := range want {
		cluster.boxes = append(cluster.boxes, sdk.BoxSummary{Name: name})
	}
	p := newPortal(t, cluster)
	var list BoxList
	if err := json.Unmarshal([]byte(p.want(p.signIn("viewer"), "GET", "/api/boxes", "", 200)), &list); err != nil || len(list.Items) != len(want) {
		t.Fatalf("%+v %v", list, err)
	}
	show := func(cpu, memory Usage) string {
		c, _ := json.Marshal(cpu)
		m, _ := json.Marshal(memory)
		return string(c) + " " + string(m)
	}
	for _, b := range list.Items {
		if got := show(b.CPU, b.Memory); got != want[b.Name] {
			t.Errorf("%s: %s\nwant %s", b.Name, got, want[b.Name])
		}
		var detail []sdk.Workload
		for _, w := range cluster.workloads {
			if w.Box != b.Name {
				continue
			}
			x := sdk.Workload{Replicas: w.Replicas, Requests: w.Requests, Limits: w.Limits}
			for _, i := range cluster.instances {
				if i.Box == w.Box && i.Workload == w.Name {
					x.Instances = append(x.Instances, i)
				}
			}
			detail = append(detail, x)
		}
		if got := show(usage(detail...)); got != want[b.Name] {
			t.Errorf("%s, its own page: %s\nwant %s", b.Name, got, want[b.Name])
		}
	}
	// A limited user gets no other Box's numbers.
	if got := p.want(p.signIn("shop-viewer"), "GET", "/api/boxes", "", 200); strings.TrimSpace(got) != `{"items":[],"total":0,"page":1,"pageSize":50,"all":0}` {
		t.Errorf("limited: %s", got)
	}
}

// Without a list, the page must not claim that nothing is used.
func TestBoxUsageListFails(t *testing.T) {
	t.Parallel()
	for _, c := range []fakeCluster{{workloadsErr: &sdk.TransportError{Err: errTest}}, {instancesErr: &sdk.TransportError{Err: errTest}}} {
		p := newPortal(t, c)
		p.want(p.signIn("viewer"), "GET", "/api/boxes", "", 502)
	}
}
