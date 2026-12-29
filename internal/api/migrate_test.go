package api

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

// migratingCluster migrates shop-db-1 from w1 to w2, and to no other node.
type migratingCluster struct {
	*changingCluster
	late, old bool
	lost      bool // the master does not answer
}

func (c *migratingCluster) GetBox(ctx context.Context, name string) (*sdk.Box, error) {
	b, err := c.changingCluster.GetBox(ctx, name)
	if err == nil {
		b.Workloads = append(b.Workloads, sdk.Workload{Box: name, Name: "agent", Plugin: "vault"})
		b.Instances = []sdk.Instance{{ID: name + "-db-1", Workload: "web", Node: "w1"}, {ID: name + "-agent-1", Workload: "agent", Node: "w1"}}
	}
	return b, err
}

func (c *migratingCluster) ListNodes(context.Context) ([]sdk.Node, error) {
	return []sdk.Node{{Name: "w1"}, {Name: "w2"}, {Name: "w3"}}, nil
}

func (c *migratingCluster) MigrationTargets(_ context.Context, id string) (*sdk.MigrationPlan, error) {
	if c.old {
		return nil, sdk.ErrIncompatible
	}
	limit := uint64(1 << 30)
	return &sdk.MigrationPlan{Instance: id, Node: "w1", Downtime: true, Volumes: []sdk.MigrationVolume{{Name: "data", VolumeUsage: sdk.VolumeUsage{LimitBytes: &limit}}},
		Targets: []sdk.MigrationTarget{{Node: "w2"}, {Node: "w3", Reason: "insufficient memory"}}}, nil
}

func (c *migratingCluster) MigrateInstance(_ context.Context, id, node string, _ sdk.ActionOptions) (res *sdk.Result, err error) {
	c.set(func() {
		c.calls = append(c.calls, id+" "+node)
		switch {
		case c.lost:
			err = &sdk.TransportError{Err: context.DeadlineExceeded}
		case c.old:
			err = sdk.ErrIncompatible
		case node != "w2":
			err = &sdk.APIError{Status: 409, Code: "conflict", Message: "cannot migrate " + id + ": " + node + ": insufficient memory"}
		default:
			res = &sdk.Result{OperationID: "op-move", Box: "shop", Phase: sdk.PhaseRunning}
			c.operations["op-move"] = res
		}
	})
	return res, err
}

func (c *migratingCluster) GetMigration(_ context.Context, op string) (m *sdk.Migration, err error) {
	c.set(func() {
		r := c.operations[op]
		if r == nil {
			err = &sdk.APIError{Status: 404, Code: "not_found"}
			return
		}
		m = &sdk.Migration{Operation: op, Phase: r.Phase, Box: r.Box, Workload: "web", Instance: "shop-db-1", From: "w1", To: "w2", Stage: sdk.MigrationCopy,
			NewInstance: "shop-db-2", Volumes: []sdk.MovedVolume{{Name: "data", SizeBytes: 100, SentBytes: 40}}}
	})
	return m, err
}

func (c *migratingCluster) AbortOperation(_ context.Context, id, _ string) (*sdk.Operation, error) {
	if c.late {
		return nil, &sdk.APIError{Status: 409, Code: "conflict"}
	}
	c.set(func() { c.operations[id].Phase = sdk.PhaseAborted })
	return &sdk.Operation{ID: id}, nil
}

const (
	migratePath   = "/api/boxes/shop/instances/shop-db-1/migration"
	migrationPath = "/api/boxes/shop/migrations/op-move"
)

func toNode(n string) string { return asJSON(MigrateRequest{n}) }

func TestMigrate(t *testing.T) {
	t.Parallel()
	cluster := &migratingCluster{changingCluster: newChanging()}
	p := newPortal(t, cluster)
	go Follow(t.Context(), cluster, p.cfg.Log, 5*time.Millisecond)
	c := p.signIn("admin")
	if got := p.want(c, "GET", migratePath, "", 200); !strings.Contains(got, `"downtime":true`) || !strings.Contains(got, `"limitBytes":1073741824`) || !strings.Contains(got, `{"node":"w3","reason":"insufficient memory"}`) {
		t.Error(got)
	}
	if len(cluster.calls) != 0 {
		t.Error("looking at it migrated the instance")
	}
	if got := strings.TrimSpace(p.want(c, "POST", migratePath, toNode("w2"), 202)); got != `{"operation":"op-move"}` {
		t.Error(got)
	}
	if got := p.want(c, "GET", migrationPath, "", 200); !strings.Contains(got, `"stage":"copy"`) || !strings.Contains(got, `"sentBytes":40`) || !strings.Contains(got, `"done":false`) {
		t.Error(got)
	}
	cluster.set(func() { cluster.operations["op-move"].Phase = sdk.PhaseSucceeded })
	if got := p.want(c, "GET", migrationPath, "", 200); !strings.Contains(got, `"done":true`) || !strings.Contains(got, `"newInstance":"shop-db-2"`) {
		t.Error(got)
	}
	for range 200 {
		if strings.Contains(p.want(c, "GET", "/api/activity", "", 200), "succeeded: shop-db-1 from w1 to w2") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Error(p.want(c, "GET", "/api/activity", "", 200))
}

func TestMigrateRefused(t *testing.T) {
	t.Parallel()
	cluster := &migratingCluster{changingCluster: newChanging()}
	p := newPortal(t, cluster)
	for _, x := range [][2]string{{"GET", migratePath}, {"POST", migratePath}, {"GET", migrationPath}, {"POST", migrationPath + "/abort"}} {
		for _, who := range []string{"viewer", "operator", "shop-operator", "new-admin"} {
			p.want(p.signIn(who), x[0], x[1], toNode("w2"), http.StatusForbidden)
		}
		p.want(p.browser(), x[0], x[1], toNode("w2"), http.StatusUnauthorized)
	}
	c := p.signIn("admin")
	p.want(c, "POST", migratePath, toNode(hidden), 404) // no node, and not in the log
	p.want(c, "POST", migratePath, `{}`, 404)
	p.want(c, "POST", strings.Replace(migratePath, "db-1", "db-9", 1), toNode("w2"), 404)
	p.want(c, "POST", strings.Replace(migratePath, "db-1", "agent-1", 1), toNode("w2"), 403)
	p.want(c, "GET", "/api/boxes/plugin-vault/instances/plugin-vault-db-1/migration", "", 403)
	if len(cluster.calls) != 0 {
		t.Errorf("the master was asked: %v", cluster.calls)
	}
	if got := p.want(c, "POST", migratePath, toNode("w3"), 409); !strings.Contains(got, "insufficient memory") || !strings.Contains(got, "Nothing was changed") {
		t.Error(got)
	}
	// A migration of another Box looks like none.
	p.want(c, "GET", "/api/boxes/shop/migrations/op-billing", "", 404)
	p.want(c, "GET", "/api/boxes/shop/migrations/a%2Fb", "", 404)
	cluster.lost = true
	if got := p.want(c, "POST", migratePath, toNode("w2"), 502); !strings.Contains(got, "may have been made") {
		t.Error(got)
	}
	cluster.lost, cluster.old = false, true
	p.want(c, "GET", migratePath, "", 502)
	if got := p.want(c, "POST", migratePath, toNode("w2"), 502); !strings.Contains(got, "Upgrade it") {
		t.Error(got)
	}
	if got := p.want(c, "GET", "/api/activity", "", 200); strings.Contains(got, hidden) {
		t.Error("the log has what was given for a node")
	}
}

func TestAbortMigration(t *testing.T) {
	t.Parallel()
	cluster := &migratingCluster{changingCluster: newChanging(), late: true}
	p := newPortal(t, cluster)
	c := p.signIn("admin")
	p.want(c, "POST", migratePath, toNode("w2"), 202)
	if got := p.want(c, "POST", migrationPath+"/abort", "", 409); !strings.Contains(got, "too late") {
		t.Error(got)
	}
	cluster.late = false
	p.want(c, "POST", migrationPath+"/abort", "", 202)
	if got := p.want(c, "GET", migrationPath, "", 200); !strings.Contains(got, `"phase":"Aborted"`) {
		t.Error(got)
	}
	if got := p.want(c, "GET", "/api/activity", "", 200); !strings.Contains(got, "abort migration") || !strings.Contains(got, "accepted: shop-db-1 from w1 to w2") {
		t.Error(got)
	}
}
