package api

import (
	"context"
	"strings"
	"testing"

	"github.com/savana-id/kontiner/sdk"
)

// scalingCluster scales web of shop, and has the same names in another Box.
type scalingCluster struct{ *limitsCluster }

func (c scalingCluster) ListAutoscalers(context.Context) ([]sdk.Autoscaler, error) {
	now := 0.45
	return []sdk.Autoscaler{
		{Box: "secret", Name: "web", Workload: "web", MinReplicas: 8, MaxReplicas: 9, TargetCPUUtilization: 0.5},
		{Box: "shop", Name: "web", Workload: "web", MinReplicas: 2, MaxReplicas: 6, TargetCPUUtilization: 0.7, CPUUtilization: &now},
	}, nil
}

func (c scalingCluster) ListWorkloads(context.Context) ([]sdk.WorkloadSummary, error) {
	return []sdk.WorkloadSummary{
		{Box: "secret", Name: "web", Recommendation: &sdk.ResourceAdvice{Requests: sdk.Resources{CPUMillis: 999}, Resize: true}},
		{Box: "shop", Name: "web", Recommendation: &sdk.ResourceAdvice{Requests: sdk.Resources{CPUMillis: 120, MemBytes: 120 * mib},
			Limits: sdk.Resources{MemBytes: 120 * mib}, Resize: true, Reasons: []string{"memory peak 100 MiB + 20% headroom"}}},
	}, nil
}

func TestWorkloadScalingAndAdvice(t *testing.T) {
	t.Parallel()
	p := newPortal(t, scalingCluster{newLimits()})
	const want = `"scaling":"manual","autoscaler":{"min":2,"max":6,"target":0.7,"now":0.45},` +
		`"advice":{"cpuRequest":120,"cpuLimit":0,"memoryRequest":125829120,"memoryLimit":125829120,"pids":128,"change":true,"reasons":["memory peak 100 MiB + 20% headroom"]}}`
	for _, who := range []string{"viewer", "shop-operator"} {
		if got := strings.TrimSpace(p.want(p.signIn(who), "GET", "/api/boxes/shop/workloads/web", "", 200)); !strings.HasSuffix(got, want) {
			t.Errorf("%s: %s", who, got)
		}
	}
	if got := strings.TrimSpace(p.want(p.signIn("viewer"), "GET", "/api/boxes/shop/workloads/agent", "", 200)); !strings.HasSuffix(got, `"scaling":""}`) {
		t.Errorf("agent: %s", got)
	}
}
