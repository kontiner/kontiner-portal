package api

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

// detailCluster has three Boxes and notes which ones it is asked for.
type detailCluster struct {
	fakeCluster
	mu    sync.Mutex
	asked []string
	// Each fails one list.
	jobsErr, servicesErr, ingressesErr, volumesErr error
}

func (c *detailCluster) GetBox(_ context.Context, name string) (*sdk.Box, error) {
	c.mu.Lock()
	c.asked = append(c.asked, name)
	c.mu.Unlock()
	at := time.Date(2026, 12, 28, 1, 2, 3, 0, time.UTC)
	switch name {
	case "shop":
		web := []sdk.Instance{
			{ID: "a", Node: "w1", Phase: "Running", Revision: 4, Ready: true, IP: "10.9.8.7", Usage: &sdk.InstanceUsage{CPUCores: new(0.25), MemoryBytes: new(uint64(64 << 20)), ReportedAt: at}},
			{ID: "b", Node: "w2", Phase: "Failed", Revision: 4, Reason: "exit code 1", Usage: &sdk.InstanceUsage{ReportedAt: at}}, // old, or ended
			{ID: "idle", Node: "w2", Phase: "Running", Revision: 4, Ready: true, Stopping: true, Usage: &sdk.InstanceUsage{CPUCores: new(0.0), MemoryBytes: new(uint64(0)), ReportedAt: at}},
			{ID: "old", Node: "w2", Phase: "Running", Revision: 3, Ready: true, Stopping: true}}
		return &sdk.Box{Name: "shop", Revision: 4, LastSucceededRevision: 3, LastOperationPhase: "Failed", Updated: at, Instances: web,
			Workloads: []sdk.Workload{
				{Box: "shop", Name: "web", Image: "registry.example/web:2", Replicas: 2, Requests: sdk.Resources{CPUMillis: 100, MemBytes: 64 << 20}, Instances: web, Env: []sdk.EnvVar{{Name: "DB_PASSWORD", Value: "dummy-Passw0rd"}}},
				{Box: "shop", Name: "off", Plugin: "vault", Image: "registry.example/off:1", Requests: sdk.Resources{CPUMillis: 50, MemBytes: 1 << 20}},
			}}, nil
	case "billing": // no workloads
		return &sdk.Box{Name: "billing", Revision: 1, Updated: at}, nil
	case "broken":
		return nil, &sdk.TransportError{Err: errors.New("dial tcp 10.1.2.3:6443: refused")}
	}
	return nil, &sdk.APIError{Status: 404, Code: "not_found", Message: "store: key not found"}
}

// ListCronJobs answers for every Box, as the master does.
func (c *detailCluster) ListCronJobs(context.Context) ([]sdk.CronJob, error) {
	if c.jobsErr != nil {
		return nil, c.jobsErr
	}
	day := time.Date(2026, 12, 26, 19, 0, 0, 0, time.UTC)
	return []sdk.CronJob{
		{Box: "secret", Name: "other-box", Schedule: "@hourly"},
		{Box: "shop", Name: "clean", Schedule: "0 2 * * *", TimeZone: "Asia/Jakarta", NextSchedule: day.AddDate(0, 0, 2),
			Runs: []sdk.CronRun{{Phase: sdk.RunSucceeded, Scheduled: day}, {Phase: sdk.RunFailed, Scheduled: day.AddDate(0, 0, 1), Reason: "exited with code 6"}}},
		{Box: "shop", Name: "new", Schedule: "@daily", Suspend: true},
	}, nil
}

func (c *detailCluster) ListServices(context.Context) ([]sdk.Service, error) {
	return []sdk.Service{
		{Box: "secret", Name: "other-box", Type: "ClusterIP"},
		{Box: "shop", Name: "web", Workload: "web", Protocol: "http", Port: 80, TargetPort: 3000, Endpoints: 1, Type: "ClusterIP", ShareWith: []string{"secret"}},
		{Box: "shop", Name: "db", Workload: "db", Protocol: "tcp", Port: 5432, TargetPort: 5432, Type: "NodePort", NodePort: 30432},
	}, c.servicesErr
}

func (c *detailCluster) ListIngresses(context.Context) ([]sdk.Ingress, error) {
	return []sdk.Ingress{
		{Box: "secret", Name: "other-box", Host: "secret.example", Path: "/"},
		{Box: "shop", Name: "web", Host: "shop.example", Path: "/", Service: "web", TLSRef: "web-tls", Backends: 1},
	}, c.ingressesErr
}

func (c *detailCluster) ListVolumes(context.Context) ([]sdk.Volume, error) {
	return []sdk.Volume{
		{Name: "no-box", Status: sdk.VolumeReady, Nodes: []string{"w9"}},
		{Name: "other-box", Box: "secret", Status: sdk.VolumeReady, Nodes: []string{"w9"}, UsedBy: "secret-1",
			Usage: &sdk.VolumeUsage{UsedBytes: new(uint64(987654321)), LimitBytes: new(uint64(987654322))}},
		{Name: "data", Box: "shop", Status: sdk.VolumeReady, Nodes: []string{"w1"}, UsedBy: "a",
			Usage: &sdk.VolumeUsage{UsedBytes: new(uint64(4096)), LimitBytes: new(uint64(8192))}},
		{Name: "empty", Box: "shop", Status: sdk.VolumeReady, Nodes: []string{"w1"}, Usage: &sdk.VolumeUsage{UsedBytes: new(uint64(0)), Unlimited: true}},
		{Name: "moved", Box: "shop", Status: sdk.VolumeMissing, UsedBy: "secret-2"},
	}, c.volumesErr
}

func TestBoxDetailForEveryRole(t *testing.T) {
	t.Parallel()
	p := newPortal(t, &detailCluster{})
	want := `{"name":"shop","revision":4,"lastSucceededRevision":3,"lastOperationPhase":"Failed","instances":2,"ready":1,"updatedAt":"2026-12-28T01:02:03Z","cpu":{"used":0.25,"partial":true,"requested":0.2},"memory":{"used":67108864,"partial":true,"requested":134217728,"limit":134217728},` +
		`"workloads":[{"name":"web","image":"registry.example/web:2","replicas":2,"instances":2,"ready":1,"cpu":{"used":0.25,"partial":true,"requested":0.2},"memory":{"used":67108864,"partial":true,"requested":134217728,"limit":134217728}},{"name":"off","image":"registry.example/off:1","replicas":0,"instances":0,"ready":0,"cpu":{"used":0,"partial":false,"requested":0},"memory":{"used":0,"partial":false,"requested":0,"limit":0}}],"cronJobs":[` +
		`{"name":"clean","schedule":"0 2 * * *","timeZone":"Asia/Jakarta","suspend":false,"active":0,"waiting":"","next":"2026-12-28T19:00:00Z","last":{"phase":"Failed","scheduled":"2026-12-27T19:00:00Z","reason":"exited with code 6"}},` +
		`{"name":"new","schedule":"@daily","timeZone":"UTC","suspend":true,"active":0,"waiting":""}],"services":[` +
		`{"name":"web","type":"ClusterIP","protocol":"http","port":80,"targetPort":3000,"workload":"web","endpoints":1},` +
		`{"name":"db","type":"NodePort","protocol":"tcp","port":5432,"targetPort":5432,"nodePort":30432,"workload":"db","endpoints":0}],"ingresses":[` +
		`{"name":"web","host":"shop.example","path":"/","service":"web","backends":1}],"volumes":[` +
		`{"name":"data","status":"Ready","nodes":["w1"],"usedBy":"a","usedBytes":4096,"limitBytes":8192,"unlimited":false},` +
		`{"name":"empty","status":"Ready","nodes":["w1"],"usedBy":"","usedBytes":0,"unlimited":true},` +
		`{"name":"moved","status":"Missing","nodes":[],"usedBy":"","unlimited":false}]}`
	// The whole answer is compared, so no environment value can be in it.
	for _, who := range []string{"viewer", "operator", "admin", "shop-viewer", "shop-operator"} {
		if got := strings.TrimSpace(p.want(p.signIn(who), "GET", "/api/boxes/shop", "", 200)); got != want {
			t.Errorf("%s: %s\nwant %s", who, got, want)
		}
	}
	p.want(p.browser(), "GET", "/api/boxes/shop", "", 401)
	p.want(p.signIn("new-admin"), "GET", "/api/boxes/shop", "", 403)
}

func TestEmptyBox(t *testing.T) {
	t.Parallel()
	p := newPortal(t, &detailCluster{})
	got := p.want(p.signIn("viewer"), "GET", "/api/boxes/billing", "", 200)
	if !strings.Contains(got, `"instances":0,"ready":0,`) || !strings.Contains(got, `"workloads":[],"cronJobs":[],"services":[],"ingresses":[],"volumes":[]`) {
		t.Errorf("empty Box: %s", got)
	}
}

func TestWorkloadForEveryRole(t *testing.T) {
	t.Parallel()
	p := newPortal(t, &detailCluster{})
	want := `{"name":"web","image":"registry.example/web:2","replicas":2,"instances":2,"ready":1,"cpu":{"used":0.25,"partial":true,"requested":0.2},"memory":{"used":67108864,"partial":true,"requested":134217728,"limit":134217728},"box":"shop","revision":4,"plugin":false,"items":[` +
		`{"id":"a","node":"w1","phase":"Running","ready":true,"stopping":false,"revision":4,"reason":"","ip":"10.9.8.7","cpuCores":0.25,"memoryBytes":67108864,"reportedAt":"2026-12-28T01:02:03Z"},` +
		`{"id":"b","node":"w2","phase":"Failed","ready":false,"stopping":false,"revision":4,"reason":"exit code 1","reportedAt":"2026-12-28T01:02:03Z"},` +
		`{"id":"idle","node":"w2","phase":"Running","ready":true,"stopping":true,"revision":4,"reason":"","cpuCores":0,"memoryBytes":0,"reportedAt":"2026-12-28T01:02:03Z"},` +
		`{"id":"old","node":"w2","phase":"Running","ready":true,"stopping":true,"revision":3,"reason":""}]}`
	for _, who := range []string{"viewer", "operator", "admin", "shop-viewer", "shop-operator"} {
		c := p.signIn(who)
		if got := strings.TrimSpace(p.want(c, "GET", "/api/boxes/shop/workloads/web", "", 200)); got != want {
			t.Errorf("%s: %s\nwant %s", who, got, want)
		}
	}
	p.want(p.browser(), "GET", "/api/boxes/shop/workloads/web", "", 401)
	p.want(p.signIn("new-admin"), "GET", "/api/boxes/shop/workloads/web", "", 403)

	c := p.signIn("viewer")
	if got := p.want(c, "GET", "/api/boxes/shop/workloads/off", "", 200); !strings.Contains(got, `"plugin":true,"items":[]`) {
		t.Errorf("a plugin's agent without instances: %s", got)
	}
	p.want(c, "GET", "/api/boxes/shop/workloads/ghost", "", 404)
	p.want(c, "GET", "/api/boxes/billing/workloads/web", "", 404) // another Box's
}

// Asking directly for a Box outside the limit tells nothing: the answer is
// the one for a Box that does not exist, and the cluster is not asked.
func TestBoxOutsideTheLimit(t *testing.T) {
	t.Parallel()
	cluster := &detailCluster{}
	p := newPortal(t, cluster)
	missing := p.want(p.signIn("viewer"), "GET", "/api/boxes/ghost", "", 404)
	cluster.asked = nil
	for who, boxes := range map[string][]string{
		"shop-viewer":   {"billing", "ghost", "broken", "SHOP", "shop%2F..%2Fbilling", "%2e%2e%2fbilling"},
		"shop-operator": {"billing", "ghost"},
		"no-boxes":      {"shop", "billing"},
		"viewer":        {"Not-A-Name", "a%2Fb", "a%00b"},
	} {
		c := p.signIn(who)
		for _, box := range boxes {
			if got := p.want(c, "GET", "/api/boxes/"+box, "", 404); got != missing {
				t.Errorf("%s, %s: %s\nwant %s", who, box, got, missing)
			}
			if got := p.want(c, "GET", "/api/boxes/"+box+"/workloads/web", "", 404); got != missing {
				t.Errorf("%s, a workload of %s: %s\nwant %s", who, box, got, missing)
			}
		}
	}
	if len(cluster.asked) != 0 {
		t.Errorf("the cluster was asked for %q", cluster.asked)
	}
}

// A new limit counts for a page that is already open.
func TestBoxTakenAway(t *testing.T) {
	t.Parallel()
	p := newPortal(t, &detailCluster{})
	admin, c := p.signIn("admin"), p.signIn("shop-viewer")
	p.want(c, "GET", "/api/boxes/shop", "", 200)
	p.want(c, "GET", "/api/boxes/shop/workloads/web", "", 200)
	p.want(admin, "PUT", "/api/users/shop-viewer", `{"role":"viewer","boxes":["billing"],"disabled":false}`, 204)
	p.want(c, "GET", "/api/boxes/shop", "", 404)
	p.want(c, "GET", "/api/boxes/shop/workloads/web", "", 404)
	p.want(c, "GET", "/api/boxes/billing", "", 200)
}

func TestBoxDetailClusterDown(t *testing.T) {
	t.Parallel()
	p := newPortal(t, &detailCluster{})
	var e ErrorBody
	got := p.want(p.signIn("viewer"), "GET", "/api/boxes/broken", "", 502)
	if json.Unmarshal([]byte(got), &e) != nil || e.Error.Code != "cluster_unreachable" || strings.Contains(got, "10.1.2.3") {
		t.Errorf("master down: %s", got)
	}
	// Without a list the page must not claim that it is empty.
	down := &sdk.TransportError{Err: errors.New("timeout")}
	for _, c := range []*detailCluster{{jobsErr: down}, {servicesErr: down}, {ingressesErr: down}, {volumesErr: down}} {
		p := newPortal(t, c)
		p.want(p.signIn("viewer"), "GET", "/api/boxes/shop", "", 502)
	}
}
