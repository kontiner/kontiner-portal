package api

import (
	"cmp"
	"net/http"
	"slices"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

// Node is one row of the Nodes page. Its address and labels are left out, and
// so is what instances have reserved: the master's list always says 0 there.
type Node struct {
	Name string `json:"name"`
	Arch string `json:"arch"`
	// Ready: it reported lately and is not fenced, as in kt get nodes.
	Ready         bool      `json:"ready"`
	Cordoned      bool      `json:"cordoned"`
	Draining      bool      `json:"draining"`
	Fenced        bool      `json:"fenced"`
	DiskPressure  bool      `json:"diskPressure"`
	LastHeartbeat time.Time `json:"lastHeartbeat,omitzero"`
	AgentVersion  string    `json:"agentVersion"`
	CPU           NodeUsage `json:"cpu"`    // in cores
	Memory        NodeUsage `json:"memory"` // in bytes
	Disk          NodeDisk  `json:"disk"`
}

// NodeUsage is what is used of a node's CPU or memory. What is not known is
// left out: the node is not ready, or its worker is too old to measure it.
type NodeUsage struct {
	// Used is of the whole host, with what runs beside Kontiner.
	Used *float64 `json:"used,omitempty"`
	// Instances is the part of all instances, with CronJob runs. Partial
	// says that some are missing from it.
	Instances *float64 `json:"instances,omitempty"`
	Partial   bool     `json:"partial"`
	// Capacity is all that the host has, and Allocatable what instances may
	// reserve of it.
	Capacity    *float64 `json:"capacity,omitempty"`
	Allocatable float64  `json:"allocatable"`
}

// NodeDisk is the filesystem of the worker's data directory, in bytes. What
// is not known is left out, as in NodeUsage.
type NodeDisk struct {
	Used *int64 `json:"used,omitempty"`
	Free *int64 `json:"free,omitempty"`
}

// NodeList is the answer of GET /api/nodes.
type NodeList struct {
	Items []Node `json:"items"`
}

func (s *server) listNodes(w http.ResponseWriter, r *http.Request, _ auth.User) {
	nodes, err := s.Cluster.ListNodes(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	instances, err := s.Cluster.ListInstances(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	loads := map[string]*load{}
	for _, n := range nodes {
		loads[n.Name] = &load{}
	}
	for _, in := range instances {
		if l := loads[in.Node]; l != nil {
			l.instance(in)
		}
	}
	now := time.Now()
	out := NodeList{Items: make([]Node, 0, len(nodes))}
	for _, n := range nodes {
		x := Node{Name: n.Name, Arch: n.Arch, Ready: n.Ready(now), Cordoned: n.Cordoned,
			Draining: n.Draining, Fenced: n.Fenced, DiskPressure: n.DiskPressure, LastHeartbeat: n.LastHeartbeat,
			AgentVersion: n.AgentVersion}
		x.CPU.Allocatable, x.Memory.Allocatable = float64(n.Allocatable.CPUMillis)/1000, float64(n.Allocatable.MemBytes)
		if u := n.Usage; u != nil {
			x.CPU.Capacity, x.Memory.Capacity = new(float64(u.Capacity.CPUMillis)/1000), new(float64(u.Capacity.MemBytes))
		}
		if x.Ready {
			x.use(n, loads[n.Name])
		}
		out.Items = append(out.Items, x)
	}
	writeJSON(w, http.StatusOK, out)
}

// use fills in what a node that reported lately uses.
func (x *Node) use(n sdk.Node, l *load) {
	cpu, memory := sum(l.running, l.cpus), sum(l.running, l.mems)
	x.CPU.Instances, x.CPU.Partial = cpu.Used, cpu.Partial
	x.Memory.Instances, x.Memory.Partial = memory.Used, memory.Partial
	u := n.Usage
	if u == nil { // an older worker or master: only the free disk is known
		x.Disk.Free = &n.FreeDiskBytes
		return
	}
	x.CPU.Used = u.CPUCores
	if m := u.MemoryBytes; m != nil {
		x.Memory.Used = new(float64(*m))
	}
	if u.DiskBytes > 0 { // else the worker could not read it, nor what is free
		x.Disk.Free, x.Disk.Used = &n.FreeDiskBytes, new(max(u.DiskBytes-n.FreeDiskBytes, 0))
	}
}

// NodeInstance is one row of a node's instances.
type NodeInstance struct {
	ID  string `json:"id"`
	Box string `json:"box"`
	// Workload or CronJob, whichever it is an instance or a run of.
	Workload string `json:"workload,omitempty"`
	CronJob  string `json:"cronJob,omitempty"`
	Phase    string `json:"phase"`
	Ready    bool   `json:"ready"`
	Stopping bool   `json:"stopping"`
}

// NodeInstances is the answer of GET /api/nodes/{node}/instances[?page=N]:
// those that have not ended, by Box and ID.
type NodeInstances struct {
	Items []NodeInstance `json:"items"`
	Page
}

func (s *server) nodeInstances(w http.ResponseWriter, r *http.Request, _ auth.User) {
	page, ok := pageOf(w, r)
	if !ok {
		return
	}
	instances, err := s.Cluster.ListInstances(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	jobs, err := s.Cluster.ListCronJobs(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	isJob := map[[2]string]bool{}
	for _, j := range jobs {
		isJob[[2]string{j.Box, j.Name}] = true
	}
	all := []NodeInstance{}
	for _, in := range instances {
		if in.Node != r.PathValue("node") || slices.Contains(ended, in.Phase) {
			continue
		}
		x := NodeInstance{ID: in.ID, Box: in.Box, Workload: in.Workload, Phase: in.Phase, Ready: in.Ready, Stopping: in.Stopping}
		if isJob[[2]string{in.Box, in.Workload}] {
			x.Workload, x.CronJob = "", in.Workload
		}
		all = append(all, x)
	}
	slices.SortFunc(all, func(a, b NodeInstance) int { return cmp.Or(cmp.Compare(a.Box, b.Box), cmp.Compare(a.ID, b.ID)) })
	var out NodeInstances
	out.Items, out.Page = cut(all, page)
	writeJSON(w, http.StatusOK, out)
}
