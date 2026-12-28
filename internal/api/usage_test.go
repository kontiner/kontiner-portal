package api

import (
	"encoding/json"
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
