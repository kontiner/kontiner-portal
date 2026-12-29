package api

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

// Limits is what each replica of a workload reserves and may use at most: CPU
// in thousandths of a core, and memory in bytes. A limit of 0 is not set.
type Limits struct {
	CPURequest    int64 `json:"cpuRequest"`
	CPULimit      int64 `json:"cpuLimit"`
	MemoryRequest int64 `json:"memoryRequest"`
	MemoryLimit   int64 `json:"memoryLimit"`
	PIDs          int64 `json:"pids"`
}

func limits(wl *sdk.Workload) Limits {
	return Limits{wl.Requests.CPUMillis, wl.Limits.CPUMillis, wl.Requests.MemBytes, wl.Limits.MemBytes, wl.PIDs}
}

// LimitsDetail is the answer of GET /api/boxes/{box}/workloads/{workload}/limits.
type LimitsDetail struct {
	Limits
	Revision int64 `json:"revision"` // the Box's
	Replicas int   `json:"replicas"`
	Volumes  bool  `json:"volumes"` // an instance stops before the next starts
	// Scaling is the mode in effect, or "" when the master is too old to say.
	Scaling string `json:"scaling"`
	// Used is the most that one instance uses now, and Peak the most that one
	// used in the past 7 days. What is not known is left out.
	Used Used `json:"used"`
	Peak Used `json:"peak"`
}

// Used is CPU in cores and memory in bytes.
type Used struct {
	CPU    *float64 `json:"cpu,omitempty"`
	Memory *float64 `json:"memory,omitempty"`
}

func (s *server) getLimits(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, wl := s.workload(w, r, u)
	if wl == nil {
		return
	}
	out := LimitsDetail{Limits: limits(wl), Revision: b.Revision, Replicas: wl.Replicas, Volumes: len(wl.Volumes) > 0, Scaling: wl.ScalingMode}
	for _, in := range wl.Instances {
		if in.Usage == nil {
			continue
		}
		if c := in.Usage.CPUCores; c != nil && (out.Used.CPU == nil || *c > *out.Used.CPU) {
			out.Used.CPU = c
		}
		if m := in.Usage.MemoryBytes; m != nil && (out.Used.Memory == nil || float64(*m) > *out.Used.Memory) {
			out.Used.Memory = new(float64(*m))
		}
	}
	if history := s.History.Client(); history != nil {
		var err error
		if out.Peak.CPU, out.Peak.Memory, err = history.Peak(r.Context(), b.Name, wl.Name, time.Now()); err != nil && r.Context().Err() == nil {
			log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err) // the form works without it
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// LimitsRequest is the body of POST /api/boxes/{box}/workloads/{workload}/limits.
type LimitsRequest struct {
	Limits
	Revision int64 `json:"revision"` // as in ScaleRequest
}

const (
	maxCPU    = 1_000_000 // 1000 cores
	maxMemory = 1 << 50
	maxPIDs   = 4 << 20 // the most that Linux has
)

// problem says what is wrong with l, or "".
func (l Limits) problem() string {
	switch {
	case l.CPURequest < 1 || l.CPURequest > maxCPU || l.MemoryRequest < 1 || l.MemoryRequest > maxMemory:
		return "Give a CPU request from 0.001 to 1000 cores, and a RAM request."
	case l.CPULimit != 0 && (l.CPULimit < l.CPURequest || l.CPULimit > maxCPU):
		return "The CPU limit must not be below the CPU request, or above 1000 cores."
	case l.MemoryLimit != 0 && (l.MemoryLimit < l.MemoryRequest || l.MemoryLimit > maxMemory):
		return "The RAM limit must not be below the RAM request."
	case l.PIDs < 0 || l.PIDs > maxPIDs:
		return fmt.Sprintf("The process limit must be from 1 to %d, or empty.", maxPIDs)
	}
	return ""
}

func (s *server) setLimits(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, wl := s.workload(w, r, u)
	if wl == nil {
		return
	}
	var req LimitsRequest
	if !decode(w, r, &req) {
		return
	}
	problem := req.problem()
	if req.Revision < 1 {
		problem = "Give the Box's revision."
	}
	patch, changes := limitsPatch(limits(wl), req.Limits)
	if problem == "" && len(changes) == 0 && req.Revision == b.Revision {
		problem = "The workload has these limits already."
	}
	if problem != "" {
		writeError(w, http.StatusBadRequest, "invalid", problem)
		return
	}
	s.change(w, r, u, b, req.Revision, "change limits", b.Name+"/"+wl.Name, strings.Join(changes, ", "),
		func(ctx context.Context) (*sdk.Result, error) {
			return s.Cluster.PatchWorkload(ctx, b.Name, wl.Name, patch, sdk.PatchOptions{IfRevision: req.Revision})
		})
}

// limitsPatch is a merge patch with only what differs, so that the rest keeps
// how the manifest writes it. nil removes a limit. changes says it in words.
func limitsPatch(from, to Limits) (patch map[string]any, changes []string) {
	requests, limits := map[string]any{}, map[string]any{}
	set := func(in map[string]any, key, name string, from, to int64, write func(int64) string) {
		if from == to {
			return
		}
		show := func(n int64) string {
			if n == 0 {
				return "none"
			}
			return write(n)
		}
		changes = append(changes, name+" "+show(from)+" -> "+show(to))
		switch {
		case to == 0:
			in[key] = nil
		case key == "pids":
			in[key] = to // a number in the manifest
		default:
			in[key] = write(to)
		}
	}
	set(requests, "cpu", "CPU request", from.CPURequest, to.CPURequest, cpuQuantity)
	set(limits, "cpu", "CPU limit", from.CPULimit, to.CPULimit, cpuQuantity)
	set(requests, "memory", "RAM request", from.MemoryRequest, to.MemoryRequest, memoryQuantity)
	set(limits, "memory", "RAM limit", from.MemoryLimit, to.MemoryLimit, memoryQuantity)
	set(limits, "pids", "process limit", from.PIDs, to.PIDs, func(n int64) string { return strconv.FormatInt(n, 10) })
	resources := map[string]any{}
	if len(requests) > 0 {
		resources["requests"] = requests
	}
	if len(limits) > 0 {
		resources["limits"] = limits
	}
	return map[string]any{"resources": resources}, changes
}

func cpuQuantity(millis int64) string { return strconv.FormatInt(millis, 10) + "m" }

func memoryQuantity(bytes int64) string {
	for _, u := range []struct {
		size int64
		name string
	}{{1 << 30, "Gi"}, {1 << 20, "Mi"}, {1 << 10, "Ki"}} {
		if bytes%u.size == 0 {
			return strconv.FormatInt(bytes/u.size, 10) + u.name
		}
	}
	return strconv.FormatInt(bytes, 10)
}

// Room is the answer of GET /api/boxes/{box}/workloads/{workload}/room. It says
// nothing else about the nodes: users limited to some Boxes may not see them.
type Room struct {
	Room string `json:"room"` // yes, no, or unknown
}

// room says whether the nodes have room for the workload with the requests cpu
// and memory of the query.
func (s *server) room(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, wl := s.workload(w, r, u)
	if wl == nil {
		return
	}
	if !mayChange(u, b, wl) {
		writeError(w, http.StatusForbidden, "forbidden", "You may not change this workload.")
		return
	}
	cpu, err1 := strconv.ParseInt(r.URL.Query().Get("cpu"), 10, 64)
	memory, err2 := strconv.ParseInt(r.URL.Query().Get("memory"), 10, 64)
	want := Limits{CPURequest: cpu, MemoryRequest: memory}
	if err1 != nil || err2 != nil || want.problem() != "" {
		writeError(w, http.StatusBadRequest, "invalid", "Give cpu and memory, the requests.")
		return
	}
	now := time.Now()
	if !s.checks.allow(u.Name, now) {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "too_many_checks", "Too many checks. Wait a minute.")
		return
	}
	nodes, err := s.checks.nodes(r.Context(), s.Cluster, now)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
			writeJSON(w, http.StatusOK, Room{"unknown"})
		}
		return
	}
	writeJSON(w, http.StatusOK, Room{roomFor(nodes, wl, sdk.Resources{CPUMillis: cpu, MemBytes: memory}, now)})
}

func mayChange(u auth.User, b *sdk.Box, wl *sdk.Workload) bool {
	return !pluginBox(b.Name) && wl.Plugin == "" && (b.Name != portalBox || u.Role.AtLeast(auth.Admin))
}

// systemWorker is the node that Kontiner keeps for its own Boxes.
const systemWorker = "master-worker-node"

// roomFor says whether every replica of wl fits when each requests want. "no" is
// certain. For "yes", one more must fit beside the present instances too, as a
// new one starts before an old one stops. The master may still find no
// node, because of what the SDK does not say, such as a nodeSelector.
func roomFor(nodes []sdk.Node, wl *sdk.Workload, want sdk.Resources, now time.Time) string {
	own := map[string]int64{}
	for _, in := range wl.Instances {
		own[in.Node]++
	}
	var beside, instead int64 // how many fit beside the present ones, and in their place
	for _, n := range nodes {
		if own[n.Name] > 0 && n.Allocated == (sdk.Resources{}) {
			return "unknown" // an older master does not say what is reserved
		}
		if n.Name == systemWorker || !n.Ready(now) || n.Fenced || n.Cordoned || n.Draining || n.DiskPressure ||
			slices.ContainsFunc(wl.Volumes, func(v string) bool { return !slices.Contains(n.Volumes, v) }) {
			continue
		}
		cpu, memory := n.Allocatable.CPUMillis-n.Allocated.CPUMillis, n.Allocatable.MemBytes-n.Allocated.MemBytes
		beside += max(0, min(cpu/want.CPUMillis, memory/want.MemBytes))
		cpu, memory = cpu+own[n.Name]*wl.Requests.CPUMillis, memory+own[n.Name]*wl.Requests.MemBytes
		instead += max(0, min(cpu/want.CPUMillis, memory/want.MemBytes))
	}
	switch {
	case len(nodes) == 0:
		return "unknown"
	case instead < int64(max(wl.Replicas, 1)):
		return "no"
	case wl.Replicas > 0 && len(wl.Volumes) == 0 && beside == 0:
		return "unknown" // it depends on the rollout settings
	}
	return "yes"
}

const (
	checksPerMinute = 10
	nodesFor        = 10 * time.Second
)

// checks limits how often users ask for room: many answers together would tell
// how much the nodes have, and each could cost the master a list.
type checks struct {
	mu     sync.Mutex
	asked  map[string][]time.Time // by user, in the past minute
	listMu sync.Mutex             // one list at a time
	listed []sdk.Node
	at     time.Time
}

func (c *checks) allow(user string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.asked == nil {
		c.asked = map[string][]time.Time{}
	}
	recent := slices.DeleteFunc(c.asked[user], func(t time.Time) bool { return now.Sub(t) >= time.Minute })
	ok := len(recent) < checksPerMinute
	if ok {
		recent = append(recent, now)
	}
	c.asked[user] = recent
	return ok
}

func (c *checks) nodes(ctx context.Context, cluster Cluster, now time.Time) ([]sdk.Node, error) {
	c.listMu.Lock()
	defer c.listMu.Unlock()
	if !c.at.IsZero() && now.Sub(c.at) < nodesFor {
		return c.listed, nil
	}
	nodes, err := cluster.ListNodes(ctx)
	if err != nil {
		return nil, err
	}
	c.listed, c.at = nodes, now
	return nodes, nil
}
