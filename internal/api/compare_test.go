package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/savana-id/kontiner/sdk"
)

// stepsCluster has a Box shop with the given revisions, oldest first; those
// that are nil are not kept.
type stepsCluster struct {
	historyCluster
	steps map[int64][]sdk.RevisionChange
	top   int64
}

func (c *stepsCluster) GetBox(ctx context.Context, name string) (*sdk.Box, error) {
	b, err := c.detailCluster.GetBox(ctx, name)
	if err == nil {
		b.Revision = c.top
	}
	return b, err
}

func (c *stepsCluster) ListRevisions(_ context.Context, box string, o sdk.RevisionOptions) (*sdk.RevisionPage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.got = append(c.got, box)
	if c.err != nil {
		return nil, c.err
	}
	p := &sdk.RevisionPage{}
	for n := min(c.top, o.Before-1); n > 0; n-- {
		changes, ok := c.steps[n]
		if !ok {
			continue
		}
		if len(p.Items) == o.Limit {
			p.Next = p.Items[len(p.Items)-1].Revision
			break
		}
		p.Items = append(p.Items, sdk.Revision{Revision: n, Caller: "kontiner:deployers/ci", Reason: private, Changes: changes})
	}
	return p, nil
}

func changed(kind, name string, fields ...sdk.FieldChange) sdk.RevisionChange {
	return sdk.RevisionChange{Kind: kind, Name: name, Change: sdk.ChangeChanged, Fields: fields}
}

func image(from, to string) sdk.FieldChange {
	return sdk.FieldChange{Name: "image", From: from, To: to}
}

// inWords is short, for the tests: a ? is Maybe.
func inWords(c Comparison) string {
	mark := map[bool]string{true: "?"}
	var out []string
	for _, x := range c.Changes {
		s := x.Name + " " + x.Change + mark[x.Maybe]
		for _, f := range x.Fields {
			s += " " + f.Name + mark[f.Maybe]
			if f.From+f.To != "" {
				s += "=" + f.From + ">" + f.To
			}
		}
		out = append(out, s)
	}
	return strings.Join(out, "; ")
}

func TestCompareAddsUp(t *testing.T) {
	t.Parallel()
	env, args := sdk.FieldChange{Name: "env"}, sdk.FieldChange{Name: "args"}
	added := sdk.RevisionChange{Kind: "Workload", Name: "job", Change: sdk.ChangeAdded}
	removed := sdk.RevisionChange{Kind: "Workload", Name: "job", Change: sdk.ChangeRemoved}
	p := newPortal(t, &stepsCluster{top: 12, steps: map[int64][]sdk.RevisionChange{
		1: {{Kind: "Workload", Name: "web", Change: sdk.ChangeAdded}},
		2: {changed("Workload", "web", image("a:1", "a:2"), env)},
		3: {changed("Workload", "web", image("a:2", "a:3"), args), added},
		// 4 is not kept.
		5:  {changed("Workload", "web", image("a:3", "a:1"), env), changed("Workload", "job", env)},
		6:  {removed, changed("Service", "web", sdk.FieldChange{Name: "port"})},
		7:  {added},
		8:  {changed("Cert", "c")},
		9:  {changed("Cert", "c")},
		10: {},
		11: {changed("Workload", "web", sdk.FieldChange{Name: "replicas", To: "2"})},
		12: {changed("Workload", "web", sdk.FieldChange{Name: "replicas", From: "2"})},
	}})
	c := p.signIn("shop-viewer")
	for _, x := range []struct {
		from, to int64
		want     string
	}{
		{1, 2, "web changed image=a:1>a:2 env"},
		{1, 3, "web changed image=a:1>a:3 env args; job added"},
		{1, 5, "web changed env? args; job added"}, // the image is the same again, env perhaps
		{2, 5, "web changed image=a:2>a:1 args env; job added"},
		{3, 6, "web changed image=a:3>a:1 env; job removed; web changed port"},
		{2, 6, "web changed image=a:2>a:1 args env; web changed port"}, // job came and went
		{5, 7, "job changed?; web changed port"},
		{2, 7, "web changed image=a:2>a:1 args env; job added; web changed port"},
		{7, 8, "c changed"},
		{7, 9, "c changed?"},
		{9, 10, ""},
		{10, 11, "web changed replicas=>2"},
		{10, 12, ""},
	} {
		body := p.want(c, "GET", fmt.Sprintf("/api/boxes/shop/comparison?from=%d&to=%d", x.from, x.to), "", 200)
		var got Comparison
		if err := json.Unmarshal([]byte(body), &got); err != nil || got.Changes == nil || got.From.Revision != x.from || got.To.Revision != x.to {
			t.Fatalf("%v: %s", err, body)
		}
		if words := inWords(got); words != x.want {
			t.Errorf("%d to %d: %q, want %q", x.from, x.to, words, x.want)
		}
	}
	for _, gone := range []string{"from=4&to=5", "from=3&to=4", "from=3&to=13", "from=3&to=9223372036854775807"} {
		if got := p.want(c, "GET", "/api/boxes/shop/comparison?"+gone, "", 404); !strings.Contains(got, `"no_revision"`) {
			t.Errorf("%s: %s", gone, got)
		}
	}
	for _, bad := range []string{"", "from=1", "to=2", "from=0&to=2", "from=-1&to=2", "from=x&to=2", "from=2&to=2", "from=3&to=2", "from=1&to=99999999999999999999"} {
		p.want(c, "GET", "/api/boxes/shop/comparison?"+bad, "", 400)
	}
}

// Whatever the cluster sends, no value but those of shownFields gets out.
func TestCompareHidesValues(t *testing.T) {
	t.Parallel()
	secret := func(names ...string) (out []sdk.FieldChange) {
		for _, n := range names {
			out = append(out, sdk.FieldChange{Name: n, From: private, To: private + "2"})
		}
		return out
	}
	fields := secret("env", "job.env", "args", "command", "secretContents", "configContents", "job.secretContents", "files", "Image", "image ")
	step := []sdk.RevisionChange{changed("Workload", "web", append(fields, image("a:1", "a:2"))...),
		{Kind: "ExternalSecret", Name: "db", Change: sdk.ChangeAdded, Fields: secret("data")}}
	p := newPortal(t, &stepsCluster{top: 3, steps: map[int64][]sdk.RevisionChange{1: {}, 2: step, 3: step}})
	for _, who := range []string{"viewer", "operator", "admin", "shop-viewer", "shop-operator"} {
		c := p.signIn(who)
		for _, q := range []string{"from=1&to=2", "from=1&to=3"} {
			body := p.want(c, "GET", "/api/boxes/shop/comparison?"+q, "", 200)
			if strings.Contains(body, "Passw0rd") || !strings.Contains(body, `"secretContents"`) || !strings.Contains(body, `"a:2"`) {
				t.Errorf("%s: %s", who, body)
			}
		}
	}
}

func TestCompareKeepsToTheBox(t *testing.T) {
	t.Parallel()
	cluster := &stepsCluster{top: 3, steps: map[int64][]sdk.RevisionChange{1: {}, 2: {}, 3: {}}}
	p := newPortal(t, cluster)
	missing := p.want(p.signIn("viewer"), "GET", "/api/boxes/ghost/comparison?from=1&to=2", "", 404)
	c := p.signIn("shop-viewer")
	p.want(p.browser(), "GET", "/api/boxes/shop/comparison?from=1&to=2", "", 401)
	p.want(p.signIn("new-admin"), "GET", "/api/boxes/shop/comparison?from=1&to=2", "", 403)
	for _, path := range []string{"billing/comparison?from=1&to=2", "billing/comparison?from=2&to=1", "billing/comparison", "billing/comparison?from=1&to=99", "shop%2F..%2Fbilling/comparison?from=1&to=2"} {
		if got := p.want(c, "GET", "/api/boxes/"+path, "", 404); got != missing {
			t.Errorf("%s: %s", path, got)
		}
	}
	if len(cluster.got) != 0 {
		t.Errorf("asked for the revisions of %q", cluster.got)
	}
	p.want(c, "GET", "/api/boxes/shop/comparison?from=1&to=2&box=billing", "", 200)
	if slices.Contains(cluster.got, "billing") {
		t.Error("asked for another Box")
	}
	p.want(p.signIn("admin"), "PUT", "/api/users/shop-viewer", `{"role":"viewer","boxes":["billing"],"disabled":false}`, 204)
	if got := p.want(c, "GET", "/api/boxes/shop/comparison?from=1&to=2", "", 404); got != missing {
		t.Errorf("taken away: %s", got)
	}
}

func TestCompareFarApart(t *testing.T) {
	t.Parallel()
	cluster := &stepsCluster{top: 1200, steps: map[int64][]sdk.RevisionChange{}}
	for n := int64(1); n <= 1200; n++ {
		cluster.steps[n] = []sdk.RevisionChange{changed("Workload", "web", image(fmt.Sprint(n-1), fmt.Sprint(n)))}
	}
	p := newPortal(t, cluster)
	c := p.signIn("viewer")
	for from, asked := range map[int64]int{1: 6, 2: 5, 201: 5, 802: 1, 801: 2} { // 200 at a time
		cluster.got = nil
		to := min(from+1000, 1001)
		body := p.want(c, "GET", fmt.Sprintf("/api/boxes/shop/comparison?from=%d&to=%d", from, to), "", 200)
		if want := fmt.Sprintf(`"name":"image","from":"%d","to":"%d"`, from, to); !strings.Contains(body, want) || len(cluster.got) > asked {
			t.Errorf("from %d: asked %d times, %s", from, len(cluster.got), body)
		}
	}
	p.want(c, "GET", "/api/boxes/shop/comparison?from=1&to=1002", "", 400)

	cluster.err = &sdk.APIError{Status: 404, Code: "unknown"}
	if got := p.want(c, "GET", "/api/boxes/shop/comparison?from=1&to=2", "", 502); !strings.Contains(got, "Upgrade") {
		t.Errorf("an older master: %s", got)
	}
	cluster.err = &sdk.TransportError{Err: errors.New("dial tcp 10.1.2.3:6443: refused")}
	if got := p.want(c, "GET", "/api/boxes/shop/comparison?from=1&to=2", "", 502); strings.Contains(got, "10.1.2.3") {
		t.Errorf("master down: %s", got)
	}
}
