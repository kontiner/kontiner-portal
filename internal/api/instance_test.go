package api

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

// instancesCluster has two instances of web in each Box, and a plugin's agent.
type instancesCluster struct {
	*changingCluster
	busy bool // a change in progress does it
}

func (c *instancesCluster) GetBox(ctx context.Context, name string) (*sdk.Box, error) {
	b, err := c.changingCluster.GetBox(ctx, name)
	if err == nil {
		b.Workloads[0].Instances = []sdk.Instance{{ID: name + "-web-aa"}, {ID: name + "-web-bb"}}
		b.Workloads = append(b.Workloads, sdk.Workload{Name: "api", Instances: []sdk.Instance{{ID: name + "-api-cc"}}},
			sdk.Workload{Name: "agent", Plugin: "vault", Instances: []sdk.Instance{{ID: name + "-agent-dd"}}})
		b.Instances = []sdk.Instance{{ID: name + "-web-aa"}, {ID: name + "-web-bb"}, {ID: name + "-api-cc"}, {ID: name + "-agent-dd"}, {ID: name + "-nightly-ee", Workload: "nightly"}}
	}
	return b, err
}

func (c *instancesCluster) DeleteInstance(ctx context.Context, id string, o sdk.ActionOptions) (*sdk.Result, error) {
	if o.IfRevision != 0 {
		return nil, errors.New("sdk: IfRevision is only for Rollback")
	}
	res, err := c.changingCluster.SetImage(ctx, "shop", id, "deleted", sdk.PatchOptions{}) // the same from here
	if err == nil && c.busy {
		return &sdk.Result{Box: "shop"}, nil
	}
	return res, err
}

const instanceWeb = "/api/boxes/shop/workloads/web/instances/shop-web-aa"

// instanceLog is what the activity log says about deleted instances, oldest first.
func instanceLog(t *testing.T, p *portal) []string {
	t.Helper()
	entries, err := p.cfg.Log.List(t.Context(), 100, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range slices.Backward(entries) {
		if e.Action == "delete instance" {
			out = append(out, e.User+" "+e.Target+" "+e.Result)
		}
	}
	return out
}

func TestDeleteInstance(t *testing.T) {
	t.Parallel()
	for _, who := range []string{"operator", "admin", "shop-operator"} {
		for phase, result := range map[string]string{sdk.PhaseSucceeded: "succeeded", sdk.PhaseFailed: "failed"} {
			cluster := &instancesCluster{changingCluster: newChanging()}
			p := newPortal(t, cluster)
			go Follow(t.Context(), cluster, p.cfg.Log, 5*time.Millisecond)
			if got := strings.TrimSpace(p.want(p.signIn(who), "DELETE", instanceWeb, "", 202)); got != `{"operation":"op-5"}` {
				t.Errorf("%s: %s", who, got)
			}
			if want := []string{"shop/shop-web-aa deleted if 0"}; !slices.Equal(cluster.calls, want) {
				t.Errorf("%s: the master got %q, want %q", who, cluster.calls, want)
			}
			cluster.set(func() { cluster.operations["op-5"].Phase = phase })
			want := []string{who + " shop/web started: shop-web-aa", who + " shop/web " + result + ": shop-web-aa"}
			for range 200 {
				if slices.Equal(instanceLog(t, p), want) {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if got := instanceLog(t, p); !slices.Equal(got, want) {
				t.Errorf("log %q, want %q", got, want)
			}
		}
	}
}

// A change in progress does it, so there is no operation to follow.
func TestDeleteInstanceDuringAChange(t *testing.T) {
	t.Parallel()
	p := newPortal(t, &instancesCluster{changingCluster: newChanging(), busy: true})
	if got := strings.TrimSpace(p.want(p.signIn("operator"), "DELETE", instanceWeb, "", 202)); got != `{"operation":""}` {
		t.Error(got)
	}
	if got, want := instanceLog(t, p), []string{"operator shop/web accepted: shop-web-aa: a change in progress replaces it"}; !slices.Equal(got, want) {
		t.Errorf("log %q, want %q", got, want)
	}
	if ids, err := p.cfg.Log.Unfinished(t.Context()); err != nil || len(ids) != 0 {
		t.Errorf("follows %q, %v", ids, err)
	}
}

func TestDeleteInstanceNotAllowed(t *testing.T) {
	t.Parallel()
	cluster := &instancesCluster{changingCluster: newChanging()}
	p := newPortal(t, cluster)
	for _, x := range []struct {
		who, path string
		status    int
		code      string
	}{
		{"viewer", "shop/workloads/web/instances/shop-web-aa", 403, "forbidden"}, {"shop-viewer", "shop/workloads/web/instances/shop-web-aa", 403, "forbidden"},
		{"new-admin", "shop/workloads/web/instances/shop-web-aa", 403, "password_change_required"},
		{"shop-operator", "billing/workloads/web/instances/billing-web-aa", 404, "not_found"},
		{"shop-operator", "shop/workloads/web/instances/billing-web-aa", 404, "not_found"}, // another Box's, through their own
		{"operator", "ghost/workloads/web/instances/shop-web-aa", 404, "not_found"},
		{"operator", "shop/workloads/ghost/instances/shop-web-aa", 404, "not_found"},
		{"operator", "shop/workloads/api/instances/shop-web-aa", 404, "not_found"},     // another workload's
		{"operator", "shop/workloads/web/instances/shop-web-00", 404, "not_found"},     // replaced already
		{"operator", "shop/workloads/web/instances/shop-web-a", 404, "not_found"},      // a part of an ID
		{"operator", "shop/workloads/web/instances/shop-nightly-ee", 404, "not_found"}, // a CronJob's run
		{"operator", "shop/workloads/nightly/instances/shop-nightly-ee", 404, "not_found"},
		{"operator", "portal/workloads/web/instances/portal-web-aa", 403, "forbidden"},
		{"operator", "plugin-vault/workloads/web/instances/plugin-vault-web-aa", 403, "plugin_managed"},
		{"admin", "plugin-vault/workloads/web/instances/plugin-vault-web-aa", 403, "plugin_managed"},
		{"admin", "shop/workloads/agent/instances/shop-agent-dd", 403, "plugin_managed"}, // the master would allow it
	} {
		if got := code(t, p.want(p.signIn(x.who), "DELETE", "/api/boxes/"+x.path, "", x.status)); got != x.code {
			t.Errorf("%s, %s: %s, want %s", x.who, x.path, got, x.code)
		}
	}
	p.want(p.browser(), "DELETE", instanceWeb, "", 401)
	if len(cluster.calls) != 0 {
		t.Errorf("the master got %q", cluster.calls)
	}
	p.want(p.signIn("admin"), "DELETE", "/api/boxes/portal/workloads/web/instances/portal-web-aa", "", 202)
}

func TestDeleteInstanceFails(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		err          error
		status       int
		code, result string
	}{
		// Replaced between the check and the request.
		{&sdk.APIError{Status: 404, Code: "not_found", Message: "no instance shop-web-aa"}, 404, "no_instance", "refused: shop-web-aa: no such instance"},
		{&sdk.APIError{Status: 409, Code: "conflict", Message: "master: instance is already stopping: shop-web-aa"}, 409, "stopping", "refused: shop-web-aa: already stopping"},
		{&sdk.TransportError{Err: errors.New("dial 10.1.2.3")}, 502, "result_unknown", "unknown: shop-web-aa: the master did not answer"},
		{&sdk.APIError{Status: 500, Code: "internal", Message: "10.1.2.3"}, 502, "", "failed: shop-web-aa: the master answered with an error"},
	} {
		cluster := &instancesCluster{changingCluster: newChanging()}
		cluster.scaleErr = x.err
		p := newPortal(t, cluster)
		body := p.want(p.signIn("operator"), "DELETE", instanceWeb, "", x.status)
		if got := code(t, body); x.code != "" && got != x.code || strings.Contains(body, "10.1.2.3") {
			t.Errorf("%v: %s", x.err, body)
		}
		if got, want := instanceLog(t, p), []string{"operator shop/web " + x.result}; !slices.Equal(got, want) {
			t.Errorf("log %q, want %q", got, want)
		}
		if len(cluster.calls) != 1 {
			t.Errorf("%v: asked %d times", x.err, len(cluster.calls))
		}
	}
}
