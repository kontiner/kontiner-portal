package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"net/http"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

// The page shows the same labels: web/src/lib/status.test.ts has these cases too.
func TestBoxStatus(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../web/src/lib/box-status.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases [][4]any
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases) < 9 {
		t.Fatal(len(cases), err)
	}
	for _, c := range cases {
		b := Box{Instances: int(c[0].(float64)), Ready: int(c[1].(float64)), LastOperationPhase: c[2].(string)}
		if got := boxStatus(b); got != c[3] {
			t.Errorf("%v: %s", c, got)
		}
	}
}

func boxesNamed(boxes []Box) string {
	var out []string
	for _, b := range boxes {
		out = append(out, b.Name)
	}
	return strings.Join(out, " ")
}

func TestSortBoxes(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 29, 8, 0, 0, 0, time.UTC)
	mem := func(name string, v ...float64) Box {
		b := Box{Name: name}
		if len(v) > 0 {
			b.CPU.Used, b.Memory.Used = &v[0], &v[0]
		}
		return b
	}
	use := []Box{mem("e"), mem("a"), mem("b", 1<<30), mem("c", 900<<20), mem("d", 0), mem("f", 0)}
	for _, c := range []struct {
		column   string
		boxes    []Box
		up, down string
	}{
		{"name", []Box{{Name: "b"}, {Name: "c"}, {Name: "a"}}, "a b c", "c b a"},
		{"status", []Box{{Name: "a", Instances: 1}, {Name: "b", Instances: 1, Ready: 1}, {Name: "c", LastOperationPhase: "Running"}, {Name: "d", Instances: 1}}, "c a d b", "b a d c"},
		{"ready", []Box{{Name: "a", Ready: 10}, {Name: "b", Ready: 9}, {Name: "c"}, {Name: "0", Ready: 9}}, "c 0 b a", "a 0 b c"},
		{"revision", []Box{{Name: "a", Revision: 10}, {Name: "b", Revision: 9}, {Name: "c", Revision: 100}}, "b a c", "c a b"},
		// Nothing used is less than unknown, which is last either way.
		{"cpu", use, "d f c b a e", "b c d f a e"},
		{"memory", use, "d f c b a e", "b c d f a e"},
		{"updated", []Box{{Name: "z"}, {Name: "a", UpdatedAt: at}, {Name: "b", UpdatedAt: at.Add(-time.Hour)}, {Name: "y"}, {Name: "0", UpdatedAt: at}}, "b 0 a y z", "0 a b y z"},
	} {
		for _, down := range []bool{false, true} {
			got := slices.Clone(c.boxes)
			sortBoxes(got, c.column, down)
			if want := map[bool]string{false: c.up, true: c.down}[down]; boxesNamed(got) != want {
				t.Errorf("%s, down %v: %s, want %s", c.column, down, boxesNamed(got), want)
			}
		}
	}
}

// countingCluster counts the looks at the whole cluster.
type countingCluster struct {
	fakeCluster
	looks atomic.Int64
	slow  time.Duration
	fail  atomic.Bool
}

func (c *countingCluster) ListBoxes(ctx context.Context) ([]sdk.BoxSummary, error) {
	c.looks.Add(1)
	select {
	case <-time.After(c.slow):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if c.fail.Load() {
		return nil, errTest
	}
	return c.fakeCluster.ListBoxes(ctx)
}

func manyBoxes(n int) *countingCluster {
	c := &countingCluster{}
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	r := rand.New(rand.NewPCG(1, 2))
	for i := range n {
		name := fmt.Sprintf("box-%05d", i)
		c.boxes = append(c.boxes, sdk.BoxSummary{Name: name, Revision: r.Int64N(40), Instances: 3, Ready: r.IntN(4),
			LastOperationPhase: []string{"Succeeded", "Failed", "Running"}[r.IntN(3)], UpdatedAt: at.Add(time.Duration(r.IntN(5000)) * time.Minute)})
		c.workloads = append(c.workloads, sdk.WorkloadSummary{Box: name, Name: "web", Replicas: 3, Requests: sdk.Resources{CPUMillis: 100, MemBytes: 1 << 20}})
		for j := range 2 {
			in := sdk.Instance{ID: fmt.Sprintf("%s-%d", name, j), Box: name, Workload: "web", Phase: "Ready", Usage: &sdk.InstanceUsage{}}
			if i%7 != 0 { // of those the use is unknown
				in.Usage.CPUCores, in.Usage.MemoryBytes = new(float64(r.IntN(50))/10), new(uint64(r.IntN(500))<<20)
			}
			c.instances = append(c.instances, in)
		}
	}
	rand.Shuffle(n, func(i, j int) { c.boxes[i], c.boxes[j] = c.boxes[j], c.boxes[i] })
	return c
}

func (p *portal) boxList(c *http.Client, query string) BoxList {
	p.t.Helper()
	var l BoxList
	if err := json.Unmarshal([]byte(p.want(c, "GET", "/api/boxes"+query, "", 200)), &l); err != nil {
		p.t.Fatal(err)
	}
	return l
}

func TestPagesOf10000Boxes(t *testing.T) {
	t.Parallel()
	const n = 10_000
	cluster := manyBoxes(n)
	p := newPortal(t, cluster)
	c := p.signIn("viewer")
	first := p.boxList(c, "")
	if len(first.Items) != 50 || first.Total != n || first.All != n || first.Page.Page != 1 || first.PageSize != 50 || first.Items[0].Name != "box-00000" || first.Items[49].Name != "box-00049" {
		t.Fatalf("first page: %d items, %d %d %d, %s", len(first.Items), first.Total, first.All, first.Page.Page, boxesNamed(first.Items))
	}
	for _, q := range []struct {
		query              string
		items, total, page int
		first              string
	}{
		{"?page=2", 50, n, 2, "box-00050"},
		{"?page=200", 50, n, 200, "box-09950"},
		{"?page=201", 50, n, 200, "box-09950"}, // it is gone: the last one
		{"?page=999999999", 50, n, 200, "box-09950"},
		{"?sort=name&down=true", 50, n, 1, "box-09999"},
		{"?search=0999", 11, 11, 1, "box-00999"},
		{"?search=BOX-099&page=2", 50, 100, 2, "box-09950"},
		{"?search=%20099%20", 50, 120, 1, "box-00099"},
		{"?search=none&page=3", 0, 0, 1, ""},
	} {
		l := p.boxList(c, q.query)
		if len(l.Items) != q.items || l.Total != q.total || l.All != n || l.Page.Page != q.page || q.items > 0 && l.Items[0].Name != q.first {
			t.Errorf("%s: %d items of %d, page %d, %s", q.query, len(l.Items), l.Total, l.Page.Page, boxesNamed(l.Items[:min(1, len(l.Items))]))
		}
	}
	for _, bad := range []string{"?page=0", "?page=-1", "?page=x", "?page=1e9", "?sort=memory%3B", "?sort=digest"} {
		p.want(c, "GET", "/api/boxes"+bad, "", 400)
	}

	// Every page of every order together is each Box once, in that order.
	all, err := (&server{Config: Config{Cluster: cluster}}).loadBoxes(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for column := range boxOrders {
		for _, down := range []bool{false, true} {
			sortBoxes(all, column, down)
			for _, page := range []int{1, 77, 200} {
				got := p.boxList(c, fmt.Sprintf("?sort=%s&down=%v&page=%d", column, down, page))
				if want := boxesNamed(all[(page-1)*50 : page*50]); boxesNamed(got.Items) != want {
					t.Errorf("%s, down %v, page %d: %s\nwant %s", column, down, page, boxesNamed(got.Items), want)
				}
			}
			if !slices.IsSortedFunc(all, func(a, b Box) int { return cmp.Compare(rank(a, column), rank(b, column)) }) {
				t.Errorf("%s, down %v: a Box without a value is not last", column, down)
			}
		}
	}
}

func rank(b Box, column string) int {
	if (column == "cpu" || column == "memory") && b.CPU.Used == nil {
		return 1
	}
	return 0
}

// What a user may not see is in no count, page, or search.
func TestPagesOfALimitedUser(t *testing.T) {
	t.Parallel()
	cluster := manyBoxes(300)
	p := newPortal(t, cluster)
	var mine []string
	for i := range 60 {
		mine = append(mine, fmt.Sprintf("box-%05d", i*3))
	}
	boxes, _ := json.Marshal(append(mine, "deleted-one"))
	admin := p.signIn("admin")
	p.want(admin, "PUT", "/api/users/shop-viewer", `{"role":"viewer","boxes":`+string(boxes)+`,"disabled":false}`, 204)
	c := p.signIn("shop-viewer")
	one, two := p.boxList(c, ""), p.boxList(c, "?page=2")
	if one.Total != 60 || one.All != 60 || len(one.Items) != 50 || len(two.Items) != 10 || boxesNamed(one.Items)+" "+boxesNamed(two.Items) != strings.Join(mine, " ") {
		t.Errorf("%d of %d: %s | %s", one.Total, one.All, boxesNamed(one.Items), boxesNamed(two.Items))
	}
	if l := p.boxList(c, "?search=box-00001"); l.Total != 0 || l.All != 60 || len(l.Items) != 0 {
		t.Errorf("found another's Box: %+v", l)
	}
	if l := p.boxList(p.signIn("no-boxes"), ""); l.Total != 0 || l.All != 0 {
		t.Errorf("no Boxes: %+v", l)
	}

	for name, want := range map[string]string{"shop-viewer": `{"items":["deleted-one"]}`, "viewer": `{"items":[]}`, "no-boxes": `{"items":[]}`} {
		if got := strings.TrimSpace(p.want(admin, "GET", "/api/users/"+name+"/missing-boxes", "", 200)); got != want {
			t.Errorf("missing of %s: %s", name, got)
		}
	}
	p.want(admin, "GET", "/api/users/ghost/missing-boxes", "", 404)
}

// Many open pages make one look at the cluster, and a failure is not kept.
func TestBoxesAreAskedForOnce(t *testing.T) {
	t.Parallel()
	cluster := &countingCluster{fakeCluster: simulated, slow: 100 * time.Millisecond}
	s := &server{Config: Config{Cluster: cluster}}
	gone, leave := context.WithCancel(t.Context())
	var wg sync.WaitGroup
	wg.Go(func() {
		if _, err := s.boxes.get(gone, s.loadBoxes); !errors.Is(err, context.Canceled) {
			t.Errorf("a browser that left: %v", err)
		}
	})
	time.Sleep(30 * time.Millisecond)
	for range 20 {
		wg.Go(func() {
			if l, err := s.boxes.get(t.Context(), s.loadBoxes); err != nil || len(l) != 3 {
				t.Errorf("%d Boxes, %v", len(l), err)
			}
		})
	}
	time.Sleep(20 * time.Millisecond)
	leave() // the look that it began goes on for the others
	wg.Wait()
	if n := cluster.looks.Load(); n != 1 {
		t.Errorf("%d looks", n)
	}
	s.boxes.at = time.Now().Add(-boxesFor)
	cluster.fail.Store(true)
	if _, err := s.boxes.get(t.Context(), s.loadBoxes); !errors.Is(err, errTest) {
		t.Errorf("an old list hides an error: %v", err)
	}
	cluster.fail.Store(false)
	if l, err := s.boxes.get(t.Context(), s.loadBoxes); err != nil || len(l) != 3 || cluster.looks.Load() != 3 {
		t.Errorf("after an error: %d Boxes, %v, %d looks", len(l), err, cluster.looks.Load())
	}
}

func BenchmarkBoxPage(b *testing.B) {
	s := &server{Config: Config{Cluster: manyBoxes(10_000)}}
	b.Run("Load", func(b *testing.B) {
		for b.Loop() {
			if _, err := s.loadBoxes(b.Context()); err != nil {
				b.Fatal(err)
			}
		}
	})
	all, _ := s.loadBoxes(b.Context())
	u := auth.User{Role: auth.Admin}
	b.Run("SortAndCut", func(b *testing.B) {
		for b.Loop() {
			var mine []Box
			for _, x := range all {
				if u.MayUseBox(x.Name) {
					mine = append(mine, x)
				}
			}
			sortBoxes(mine, "memory", true)
		}
	})
}
