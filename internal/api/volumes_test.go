package api

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

// volumeCluster creates volumes like a master: it does not look at the node.
type volumeCluster struct {
	*changingCluster
	nodes   []sdk.Node
	volumes []sdk.Volume
	fail    error
	leave   func() // the browser goes away before the master has it
}

func (c *volumeCluster) ListNodes(context.Context) ([]sdk.Node, error) { return c.nodes, nil }

func (c *volumeCluster) ListVolumes(context.Context) (v []sdk.Volume, err error) {
	c.set(func() { v = slices.Clone(c.volumes) })
	return v, nil
}

func (c *volumeCluster) CreateVolume(ctx context.Context, name, node string) (*sdk.VolumeRequest, error) {
	if c.leave != nil {
		c.leave()
		select {
		case <-ctx.Done():
		case <-time.After(300 * time.Millisecond):
		}
	}
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	c.set(func() {
		c.calls = append(c.calls, name+" "+node)
		if c.fail == nil {
			c.volumes = append(c.volumes, sdk.Volume{Name: name, Status: sdk.VolumeCreating, RequestedOn: node})
		}
	})
	return &sdk.VolumeRequest{Name: name, Node: node}, c.fail
}

func newVolumes() *volumeCluster {
	now, u := time.Now(), &sdk.NodeUsage{DiskBytes: 100}
	return &volumeCluster{changingCluster: newChanging(), nodes: []sdk.Node{
		{Name: "w1", LastHeartbeat: now, FreeDiskBytes: 50, Usage: u},
		{Name: "old", LastHeartbeat: now, FreeDiskBytes: 50},
		{Name: "silent", LastHeartbeat: now.Add(-time.Hour), FreeDiskBytes: 50, Usage: u},
		{Name: "fenced", LastHeartbeat: now, FreeDiskBytes: 50, Usage: u, Fenced: true},
		{Name: "cordoned", LastHeartbeat: now, FreeDiskBytes: 50, Usage: u, Cordoned: true},
		{Name: "draining", LastHeartbeat: now, FreeDiskBytes: 50, Usage: u, Draining: true},
		{Name: "full", LastHeartbeat: now, FreeDiskBytes: 50, Usage: u, DiskPressure: true},
		{Name: "unread", LastHeartbeat: now, FreeDiskBytes: 50, Usage: &sdk.NodeUsage{}},
	}, volumes: []sdk.Volume{
		{Name: "held", Status: sdk.VolumeReady, Nodes: []string{"old"}},
		{Name: "asked", Status: sdk.VolumeCreating, RequestedOn: "w1"},
		{Name: "declared", Status: sdk.VolumeMissing, Box: "shop"},
	}}
}

func volumeLog(t *testing.T, p *portal) []string {
	t.Helper()
	entries, err := p.cfg.Log.List(t.Context(), 100, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range slices.Backward(entries) {
		if e.Action == "create volume" {
			out = append(out, e.User+" "+e.Target+": "+e.Result)
		}
	}
	return out
}

func TestCreateVolume(t *testing.T) {
	t.Parallel()
	cluster := newVolumes()
	p := newPortal(t, cluster)
	c := p.signIn("admin")
	long := strings.Repeat("a", 63)
	for _, x := range []struct {
		name, node, size string
		status           int
		code             string
	}{
		{"", "w1", "1", 400, "invalid_name"},
		{"../etc", "w1", "1", 400, "invalid_name"},
		{"Data", "w1", "1", 400, "invalid_name"},
		{"data-", "w1", "1", 400, "invalid_name"},
		{`data\n`, "w1", "1", 400, "invalid_name"},
		{long + "a", "w1", "1", 400, "invalid_name"},
		{"data", "w1", "0", 400, "invalid_size"},
		{"data", "w1", "-1", 400, "invalid_size"},
		{"data", "nowhere", "1", 404, "no_node"},
		{"held", "w1", "1", 409, "volume_exists"},
		{"held", "old", "1", 409, "volume_exists"},
		{"asked", "w1", "1", 409, "volume_exists"},
		{"data", "silent", "1", 409, "node_unavailable"},
		{"data", "fenced", "1", 409, "node_unavailable"},
		{"data", "cordoned", "1", 409, "node_unavailable"},
		{"data", "draining", "1", 409, "node_unavailable"},
		{"data", "unread", "1", 409, "node_unavailable"},
		{"data", "full", "1", 409, "no_room"},
		{"data", "w1", "51", 409, "no_room"},
	} {
		if got := code(t, p.want(c, "POST", "/api/volumes", `{"name":"`+x.name+`","node":"`+x.node+`","size":`+x.size+`}`, x.status)); got != x.code {
			t.Errorf("%s on %s, %s: %s", x.name, x.node, x.size, got)
		}
	}
	for _, size := range []string{`1.5`, `"1"`, `1e30`} {
		p.want(c, "POST", "/api/volumes", `{"name":"data","node":"w1","size":`+size+`}`, 400)
	}
	if len(cluster.calls) != 0 {
		t.Fatalf("the master got %q", cluster.calls)
	}
	p.want(c, "GET", "/api/volumes/data", "", 404)
	p.want(c, "POST", "/api/volumes", `{"name":"data","node":"w1","size":50}`, 204)
	p.want(c, "POST", "/api/volumes", `{"name":"data","node":"w1","size":50}`, 409)
	p.want(c, "POST", "/api/volumes", `{"name":"`+long+`","node":"old","size":1}`, 204)
	p.want(c, "POST", "/api/volumes", `{"name":"declared","node":"w1","size":1}`, 204)
	if want := []string{"data w1", long + " old", "declared w1"}; !slices.Equal(cluster.calls, want) {
		t.Errorf("the master got %q", cluster.calls)
	}
	if got := strings.TrimSpace(p.want(c, "GET", "/api/volumes/data", "", 200)); got != `{"status":"Creating","nodes":[]}` {
		t.Error(got)
	}
	wantLog(t, volumeLog(t, p), "admin held on w1: refused: the name is taken", "admin held on old: refused: the name is taken", "admin asked on w1: refused: the name is taken",
		"admin data on silent: refused: the node was not ready", "admin data on fenced: refused: the node was not ready",
		"admin data on cordoned: refused: the node was cordoned", "admin data on draining: refused: the node was cordoned",
		"admin data on unread: refused: the free disk was not known", "admin data on full: refused: the disk was almost full", "admin data on w1: refused: too little free disk",
		"admin data on w1: requested", "admin data on w1: refused: the name is taken", "admin "+long+" on old: requested", "admin declared on w1: requested")
}

func TestCreateVolumeWhenTheMasterRefuses(t *testing.T) {
	t.Parallel()
	for _, x := range []struct {
		err         error
		status      int
		code, entry string
	}{
		{&sdk.APIError{Status: 409, Code: "conflict"}, 409, "volume_exists", "refused: the name is taken"},
		{&sdk.APIError{Status: 404, Code: "not_found"}, 404, "no_node", "refused: no such node"},
		{&sdk.TransportError{Err: errors.New("reset")}, 502, "result_unknown", "unknown: the master did not answer"},
	} {
		cluster := newVolumes()
		cluster.fail = x.err
		p := newPortal(t, cluster)
		if got := code(t, p.want(p.signIn("admin"), "POST", "/api/volumes", `{"name":"data","node":"w1","size":1}`, x.status)); got != x.code {
			t.Error(got)
		}
		wantLog(t, volumeLog(t, p), "admin data on w1: "+x.entry)
	}
}

// The browser goes away while the master works: the volume is still asked for,
// and the log has it.
func TestCreateVolumeWithoutTheBrowser(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cluster := newVolumes()
	cluster.leave = cancel
	p := newPortal(t, cluster)
	c := p.signIn("admin")
	req, err := http.NewRequestWithContext(ctx, "POST", p.srv.URL+"/api/volumes", strings.NewReader(`{"name":"data","node":"w1","size":1}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if res, err := c.Do(req); err == nil {
		res.Body.Close()
		t.Fatal("the browser did not go away")
	}
	for end := time.Now().Add(5 * time.Second); len(volumeLog(t, p)) == 0 && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	wantLog(t, volumeLog(t, p), "admin data on w1: requested")
}
