package api

import (
	"cmp"
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

const (
	// boxPage is how many Boxes one answer holds.
	boxPage = 50
	// boxesFor is how long one look at every Box serves every user. It costs
	// the master about a second for 10,000 Boxes, and each open page asks again
	// every few seconds.
	boxesFor = 2 * time.Second
)

// BoxList is the answer of
// GET /api/boxes[?search=TEXT][&sort=COLUMN][&down=true][&page=N].
type BoxList struct {
	Items []Box `json:"items"`
	// Total is how many the search finds, and All how many there are without
	// it. Both count only what the user may see.
	Total int `json:"total"`
	All   int `json:"all"`
	// Page is from 1. It is the last one when the one asked for is after it.
	Page     int `json:"page"`
	PageSize int `json:"pageSize"`
}

// boxOrders compare Boxes by the columns of the table, up. The second result
// says of which the value is not known.
var boxOrders = map[string]func(a, b Box) (order int, unknownA, unknownB bool){
	"name":     byValue(func(b Box) string { return b.Name }),
	"status":   byValue(boxStatus),
	"ready":    byValue(func(b Box) int { return b.Ready }),
	"revision": byValue(func(b Box) int64 { return b.Revision }),
	"cpu":      byUse(func(b Box) *float64 { return b.CPU.Used }),
	"memory":   byUse(func(b Box) *float64 { return b.Memory.Used }),
	"updated": func(a, b Box) (int, bool, bool) {
		return a.UpdatedAt.Compare(b.UpdatedAt), a.UpdatedAt.IsZero(), b.UpdatedAt.IsZero()
	},
}

func byValue[T cmp.Ordered](value func(Box) T) func(a, b Box) (int, bool, bool) {
	return func(a, b Box) (int, bool, bool) { return cmp.Compare(value(a), value(b)), false, false }
}

func byUse(value func(Box) *float64) func(a, b Box) (int, bool, bool) {
	return func(a, b Box) (int, bool, bool) {
		x, y := value(a), value(b)
		if x == nil || y == nil {
			return 0, x == nil, y == nil
		}
		return cmp.Compare(*x, *y), false, false
	}
}

// boxStatus is the label that the page shows for a Box: boxStatus in
// web/src/lib/status.ts, and both are tested with web/src/lib/box-status.json.
func boxStatus(b Box) string {
	switch {
	case !slices.Contains([]string{"Succeeded", "Failed", "Aborted", ""}, b.LastOperationPhase):
		return "In progress"
	case b.Ready < b.Instances:
		return "Not ready"
	case b.LastOperationPhase == "Failed":
		return "Last change failed"
	case b.LastOperationPhase == "Aborted":
		return "Last change aborted"
	case b.Instances == 0:
		return "No instances"
	}
	return "Ready"
}

// sortBoxes sorts by a column. Boxes without a value come last either way, and
// equal ones are in the order of their names.
func sortBoxes(boxes []Box, column string, down bool) {
	compare := boxOrders[column]
	slices.SortFunc(boxes, func(a, b Box) int {
		order, noA, noB := compare(a, b)
		switch {
		case noA != noB && noA:
			return 1
		case noA != noB:
			return -1
		case noA:
			order = 0
		case down:
			order = -order
		}
		return cmp.Or(order, cmp.Compare(a.Name, b.Name))
	})
}

func (s *server) listBoxes(w http.ResponseWriter, r *http.Request, u auth.User) {
	q := r.URL.Query()
	column, page := cmp.Or(q.Get("sort"), "name"), 1
	if v := q.Get("page"); v != "" {
		var err error
		if page, err = strconv.Atoi(v); err != nil || page < 1 {
			writeError(w, http.StatusBadRequest, "invalid", "page must be a number from 1.")
			return
		}
	}
	if boxOrders[column] == nil {
		writeError(w, http.StatusBadRequest, "invalid", "There is no such column to sort by.")
		return
	}
	boxes, err := s.boxes.get(r.Context(), s.loadBoxes)
	if err != nil {
		clusterError(w, r, err)
		return
	}
	out := BoxList{PageSize: boxPage}
	// What the user may not see must not count, so it goes first.
	search, found := strings.ToLower(strings.TrimSpace(q.Get("search"))), []Box{}
	for _, b := range boxes {
		if !u.MayUseBox(b.Name) {
			continue
		}
		out.All++
		if strings.Contains(b.Name, search) {
			found = append(found, b)
		}
	}
	sortBoxes(found, column, q.Get("down") == "true")
	out.Total = len(found)
	out.Page = min(page, max(1, (out.Total+boxPage-1)/boxPage))
	from := (out.Page - 1) * boxPage
	out.Items = found[from:min(from+boxPage, out.Total)]
	writeJSON(w, http.StatusOK, out)
}

// MissingBoxes is the answer of GET /api/users/{name}/missing-boxes: those in
// the user's list that do not exist now.
type MissingBoxes struct {
	Items []string `json:"items"`
}

func (s *server) missingBoxes(w http.ResponseWriter, r *http.Request, _ auth.User) {
	users, err := s.Auth.Users(r.Context())
	if err != nil {
		usersError(w, r, err)
		return
	}
	i := slices.IndexFunc(users, func(a auth.Account) bool { return a.Name == r.PathValue("name") })
	if i < 0 {
		writeError(w, http.StatusNotFound, "not_found", "There is no such user.")
		return
	}
	boxes, err := s.boxes.get(r.Context(), s.loadBoxes)
	if err != nil {
		clusterError(w, r, err)
		return
	}
	exists := make(map[string]bool, len(boxes))
	for _, b := range boxes {
		exists[b.Name] = true
	}
	out := MissingBoxes{Items: []string{}}
	for _, name := range users[i].Boxes {
		if !exists[name] {
			out.Items = append(out.Items, name)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// boxCache keeps every Box for boxesFor. Requests at the same time share one
// look, whose failure is not kept. The Boxes are of the whole cluster: who
// reads them must check what the user may see.
type boxCache struct {
	mu      sync.Mutex
	at      time.Time // when the look at boxes began
	boxes   []Box     // nobody changes it
	loading *boxLoad
}

type boxLoad struct {
	done  chan struct{}
	boxes []Box
	err   error
}

func (c *boxCache) get(ctx context.Context, load func(context.Context) ([]Box, error)) ([]Box, error) {
	c.mu.Lock()
	if c.boxes != nil && time.Since(c.at) < boxesFor {
		defer c.mu.Unlock()
		return c.boxes, nil
	}
	l := c.loading
	if l == nil {
		l = &boxLoad{done: make(chan struct{})}
		c.loading = l
		began := time.Now()
		go func() { // it goes on for the others when this browser goes away
			l.boxes, l.err = load(context.WithoutCancel(ctx))
			c.mu.Lock()
			if c.loading = nil; l.err == nil {
				c.at, c.boxes = began, l.boxes
			}
			c.mu.Unlock()
			close(l.done)
		}()
	}
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-l.done:
		return l.boxes, l.err
	}
}

// loadBoxes asks the master for every Box and adds up what each uses. That is
// three requests, however many Boxes there are.
func (s *server) loadBoxes(ctx context.Context) ([]Box, error) {
	var (
		boxes     []sdk.BoxSummary
		workloads []sdk.WorkloadSummary
		instances []sdk.Instance
		errs      [3]error
		wg        sync.WaitGroup
	)
	wg.Go(func() { boxes, errs[0] = s.Cluster.ListBoxes(ctx) })
	wg.Go(func() { workloads, errs[1] = s.Cluster.ListWorkloads(ctx) })
	wg.Go(func() { instances, errs[2] = s.Cluster.ListInstances(ctx) })
	wg.Wait()
	if err := cmp.Or(errs[0], errs[1], errs[2]); err != nil {
		return nil, err
	}
	loads := make(map[string]*load, len(boxes))
	for _, b := range boxes {
		loads[b.Name] = &load{}
	}
	type key struct{ box, workload string }
	known := make(map[key]bool, len(workloads))
	for _, wl := range workloads {
		if l := loads[wl.Box]; l != nil {
			known[key{wl.Box, wl.Name}] = true
			l.workload(wl.Replicas, wl.Requests, wl.Limits)
		}
	}
	for _, in := range instances {
		if known[key{in.Box, in.Workload}] { // not a CronJob's run
			loads[in.Box].instance(in)
		}
	}
	out := make([]Box, 0, len(boxes))
	for _, b := range boxes {
		cpu, memory := loads[b.Name].usage()
		out = append(out, Box{Name: b.Name, Revision: b.Revision, LastSucceededRevision: b.LastSucceededRevision,
			LastOperationPhase: b.LastOperationPhase, Instances: b.Instances, Ready: b.Ready, UpdatedAt: b.UpdatedAt, CPU: cpu, Memory: memory})
	}
	return out, nil
}
