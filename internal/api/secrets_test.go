package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

type secretsCluster struct {
	instancesCluster
	asked []string
	err   error
}

func (c *secretsCluster) ListSecrets(_ context.Context, box string) ([]sdk.SecretMetadata, error) {
	c.set(func() { c.asked = append(c.asked, box) })
	if box != "shop" {
		return nil, c.err
	}
	return []sdk.SecretMetadata{{Name: "tls", Keys: []string{"tls.key", "tls.crt"}, Source: "vault:kontiner/shop/tls", SourceVersion: 7, UpdatedAt: time.Date(2026, 12, 28, 1, 2, 3, 0, time.UTC)}, {Name: "db"}}, c.err
}

func TestSecrets(t *testing.T) {
	t.Parallel()
	c := &secretsCluster{instancesCluster: instancesCluster{changingCluster: newChanging()}}
	p := newPortal(t, c)
	const want = `[{"name":"db","keys":[],"synced":false},{"name":"tls","keys":["tls.crt","tls.key"],"synced":true,"updatedAt":"2026-12-28T01:02:03Z"}]`
	for _, who := range []string{"viewer", "operator", "admin", "shop-viewer", "shop-operator"} {
		if got := strings.TrimSpace(p.want(p.signIn(who), "GET", "/api/boxes/shop/secrets", "", 200)); got != want {
			t.Errorf("%s: %s", who, got)
		}
	}
	if got := strings.TrimSpace(p.want(p.signIn("viewer"), "GET", "/api/boxes/billing/secrets", "", 200)); got != "[]" {
		t.Errorf("a Box without Secrets: %s", got)
	}
	c.asked = nil
	p.want(p.browser(), "GET", "/api/boxes/shop/secrets", "", 401)
	p.want(p.signIn("new-admin"), "GET", "/api/boxes/shop/secrets", "", 403)
	p.want(p.signIn("shop-viewer"), "GET", "/api/boxes/billing/secrets", "", 404)
	p.want(p.signIn("viewer"), "GET", "/api/boxes/ghost/secrets", "", 404)
	if len(c.asked) != 0 {
		t.Errorf("asked for the Secrets of %q", c.asked)
	}
	c.err = &sdk.TransportError{Err: errors.New("dial 10.1.2.3")}
	if got := p.want(p.signIn("viewer"), "GET", "/api/boxes/shop/secrets", "", 502); strings.Contains(got, "10.1.2.3") || strings.Contains(got, "tls") {
		t.Error(got)
	}
}

func TestInstance(t *testing.T) {
	t.Parallel()
	c := &instanceCluster{instancesCluster{changingCluster: newChanging()}}
	p := newPortal(t, c)
	for id, want := range map[string]string{
		"shop-web-aa":     `"revision":4,"reason":"","ip":"10.88.0.5","workload":"web"}`,
		"shop-nightly-ee": `"revision":0,"reason":"","cronJob":"nightly"}`, // no IP yet
	} {
		for _, who := range []string{"viewer", "shop-viewer", "admin"} {
			if got := strings.TrimSpace(p.want(p.signIn(who), "GET", "/api/boxes/shop/instances/"+id, "", 200)); !strings.HasSuffix(got, want) || !strings.Contains(got, id) {
				t.Errorf("%s: %s", who, got)
			}
		}
	}
	p.want(p.browser(), "GET", "/api/boxes/shop/instances/shop-web-aa", "", 401)
	p.want(p.signIn("shop-viewer"), "GET", "/api/boxes/billing/instances/billing-web-aa", "", 404)
	p.want(p.signIn("shop-viewer"), "GET", "/api/boxes/shop/instances/billing-web-aa", "", 404)
	p.want(p.signIn("viewer"), "GET", "/api/boxes/shop/instances/ghost", "", 404)
}

type instanceCluster struct{ instancesCluster }

func (c *instanceCluster) GetBox(ctx context.Context, name string) (*sdk.Box, error) {
	b, err := c.instancesCluster.GetBox(ctx, name)
	if err == nil {
		b.Instances[0].Workload, b.Instances[0].Revision, b.Instances[0].IP = "web", 4, "10.88.0.5"
	}
	return b, err
}
