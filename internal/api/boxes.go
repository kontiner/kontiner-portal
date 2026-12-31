package api

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

// Box is one row of the Boxes page.
type Box struct {
	Name                  string    `json:"name"`
	Revision              int64     `json:"revision"`
	LastSucceededRevision int64     `json:"lastSucceededRevision"` // 0: none yet
	LastOperationPhase    string    `json:"lastOperationPhase"`    // "" when unknown
	Instances             int       `json:"instances"`             // without those being stopped
	Ready                 int       `json:"ready"`
	UpdatedAt             time.Time `json:"updatedAt"`
	CPU                   Usage     `json:"cpu"` // of its workloads
	Memory                Usage     `json:"memory"`
}

// BoxDetail is the answer of GET /api/boxes/{box}.
type BoxDetail struct {
	Box
	Workloads []Workload `json:"workloads"`
	CronJobs  []CronJob  `json:"cronJobs"`
	Services  []Service  `json:"services"`
	Ingresses []Ingress  `json:"ingresses"`
	Volumes   []Volume   `json:"volumes"`
	Events    []Event    `json:"events"` // the newest, newest first
}

// maxEvents is how many events of a Box its page shows.
const maxEvents = 10

// Event is one thing that happened to a Box: a step of an operation, or a
// workload's last out-of-memory kill.
type Event struct {
	Time    time.Time `json:"time"`
	Type    string    `json:"type"` // one of sdk.Event*, or "" from an older master
	Message string    `json:"message"`
}

// Volume is one row of the volumes that a Box declares.
type Volume struct {
	Name   string   `json:"name"`
	Status string   `json:"status"` // Ready, Creating, or Missing
	Nodes  []string `json:"nodes"`  // that hold a copy
	UsedBy string   `json:"usedBy"` // this Box's instance that mounts it, or ""
	// UsedBytes and LimitBytes are left out when they are not known.
	// LimitBytes is also left out when Unlimited says that there is none.
	// Neither says anything about the free space of the node.
	UsedBytes  *uint64 `json:"usedBytes,omitempty"`
	LimitBytes *uint64 `json:"limitBytes,omitempty"`
	Unlimited  bool    `json:"unlimited"`
}

// Service is one row of a Box's Services. It does not say which other Boxes
// may reach the Service: the user may not be allowed to know their names.
type Service struct {
	Name       string `json:"name"`
	Type       string `json:"type"` // ClusterIP or NodePort
	Protocol   string `json:"protocol"`
	Port       int    `json:"port"`
	TargetPort int    `json:"targetPort"`
	NodePort   int    `json:"nodePort,omitempty"`
	Workload   string `json:"workload"`
	Endpoints  int    `json:"endpoints"` // ready instances it reaches
}

// Ingress is one row of a Box's Ingresses.
type Ingress struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	Path     string `json:"path"`
	Service  string `json:"service"`
	Backends int    `json:"backends"` // ready instances behind it
}

// CronJob is one row of a Box's CronJobs.
type CronJob struct {
	Name     string `json:"name"`
	Schedule string `json:"schedule"`
	TimeZone string `json:"timeZone"` // of the schedule
	Suspend  bool   `json:"suspend"`
	Active   int    `json:"active"`  // runs in progress
	Waiting  string `json:"waiting"` // why a due run has not started yet, or ""
	// Next is left out when no run is planned, and Last before the first run.
	Next time.Time `json:"next,omitzero"`
	Last *CronRun  `json:"last,omitempty"`
}

// CronRun is a CronJob's latest run.
type CronRun struct {
	Phase     string    `json:"phase"`
	Scheduled time.Time `json:"scheduled"`
	Reason    string    `json:"reason"`
}

// Workload is one row of a Box's workloads. It has no environment: viewers
// must not see the values.
type Workload struct {
	Name      string `json:"name"`
	Image     string `json:"image"`
	Replicas  int    `json:"replicas"`  // wanted
	Instances int    `json:"instances"` // placed, without those being stopped
	Ready     int    `json:"ready"`
	CPU       Usage  `json:"cpu"`
	Memory    Usage  `json:"memory"`
}

// box returns the Box that the path names, or answers the request and
// returns nil.
func (s *server) box(w http.ResponseWriter, r *http.Request, u auth.User) *sdk.Box {
	name := r.PathValue("box")
	// A Box that the user may not see is answered like one that does not
	// exist, before the cluster is asked, so the answer tells nothing.
	if !auth.ValidBox(name) || !u.MayUseBox(name) {
		noBox(w)
		return nil
	}
	b, err := s.Cluster.GetBox(r.Context(), name)
	if errors.Is(err, sdk.ErrNotFound) {
		noBox(w)
		return nil
	}
	if err != nil {
		clusterError(w, r, err)
		return nil
	}
	return b
}

func (s *server) getBox(w http.ResponseWriter, r *http.Request, u auth.User) {
	b := s.box(w, r, u)
	if b == nil {
		return
	}
	// These lists are of every Box.
	jobs, err := s.Cluster.ListCronJobs(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	services, err := s.Cluster.ListServices(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	ingresses, err := s.Cluster.ListIngresses(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	volumes, err := s.Cluster.ListVolumes(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	out := BoxDetail{Workloads: make([]Workload, 0, len(b.Workloads)), CronJobs: []CronJob{}, Services: []Service{}, Ingresses: []Ingress{}, Volumes: []Volume{}, Events: recent(b.Events)}
	out.Box = Box{Name: b.Name, Revision: b.Revision, LastSucceededRevision: b.LastSucceededRevision,
		LastOperationPhase: b.LastOperationPhase, UpdatedAt: b.Updated}
	out.Instances, out.Ready = count(b.Instances)
	out.CPU, out.Memory = usage(b.Workloads...)
	for _, wl := range b.Workloads {
		out.Workloads = append(out.Workloads, workload(wl))
	}
	for _, j := range jobs {
		if j.Box == b.Name {
			out.CronJobs = append(out.CronJobs, cronJob(j))
		}
	}
	for _, v := range services {
		if v.Box == b.Name {
			out.Services = append(out.Services, Service{Name: v.Name, Type: v.Type, Protocol: v.Protocol, Port: v.Port,
				TargetPort: v.TargetPort, NodePort: v.NodePort, Workload: v.Workload, Endpoints: v.Endpoints})
		}
	}
	for _, v := range ingresses {
		if v.Box == b.Name {
			out.Ingresses = append(out.Ingresses, Ingress{Name: v.Name, Host: v.Host, Path: v.Path, Service: v.Service, Backends: v.Backends})
		}
	}
	for _, v := range volumes {
		if v.Box != b.Name {
			continue
		}
		x := Volume{Name: v.Name, Status: v.Status, Nodes: append([]string{}, v.Nodes...)}
		// A volume can have moved here from another Box whose instance still
		// runs; that name is not for this Box's users.
		if slices.ContainsFunc(b.Instances, func(in sdk.Instance) bool { return in.ID == v.UsedBy }) {
			x.UsedBy = v.UsedBy
		}
		if u := v.Usage; u != nil {
			x.UsedBytes, x.LimitBytes, x.Unlimited = u.UsedBytes, u.LimitBytes, u.Unlimited
		}
		out.Volumes = append(out.Volumes, x)
	}
	writeJSON(w, http.StatusOK, out)
}

// recent returns the newest events, newest first. The master gives those of
// one Box, oldest first. It also notes each phase of an operation ("phase ->
// Running"), which its start and its end say already.
func recent(events []sdk.BoxEvent) []Event {
	out := make([]Event, 0, maxEvents)
	for _, e := range slices.Backward(events) {
		if len(out) == maxEvents {
			break
		}
		if e.Type == sdk.EventProgress && strings.HasPrefix(e.Message, "phase -> ") {
			continue
		}
		out = append(out, Event{Time: e.Time, Type: e.Type, Message: e.Message})
	}
	return out
}

func cronJob(j sdk.CronJob) CronJob {
	x := CronJob{Name: j.Name, Schedule: j.Schedule, TimeZone: cmp.Or(j.TimeZone, "UTC"), Suspend: j.Suspend,
		Active: j.Active, Waiting: j.Waiting, Next: j.NextSchedule}
	if n := len(j.Runs); n > 0 {
		last := j.Runs[n-1]
		x.Last = &CronRun{Phase: last.Phase, Scheduled: last.Scheduled, Reason: last.Reason}
	}
	return x
}

func workload(wl sdk.Workload) Workload {
	x := Workload{Name: wl.Name, Image: wl.Image, Replicas: wl.Replicas}
	x.Instances, x.Ready = count(wl.Instances)
	x.CPU, x.Memory = usage(wl)
	if wl.Limits.CPUMillis == 0 {
		x.CPU.Limit = nil // also with no replicas, where the sum is 0
	}
	return x
}

// WorkloadDetail is the answer of GET /api/boxes/{box}/workloads/{workload}.
type WorkloadDetail struct {
	Workload
	Box string `json:"box"`
	// Revision is the Box's; an instance of an older one is being replaced.
	Revision int64 `json:"revision"`
	// Plugin says that a plugin manages the Box, or the workload as its agent,
	// so nobody changes it here.
	Plugin bool `json:"plugin"`
	// Items has every instance, also those being stopped.
	Items []Instance `json:"items"`
	// Scaling is the mode in effect, or "" when the master does not say.
	Scaling string `json:"scaling"`
	// Autoscaler is left out when the workload has none.
	Autoscaler *Autoscaler `json:"autoscaler,omitempty"`
	// Advice is left out until the master has measured for a day.
	Advice *Advice `json:"advice,omitempty"`
}

// Autoscaler is what changes the replicas of a workload by its CPU use.
type Autoscaler struct {
	Min    int     `json:"min"`
	Max    int     `json:"max"`
	Target float64 `json:"target"` // CPU use to keep, as a part of the request
	// Now is what was last measured, left out when it is not known.
	Now *float64 `json:"now,omitempty"`
}

// Advice is what Kontiner recommends for each replica. Its PIDs are the
// present ones, as nothing is recommended for them.
type Advice struct {
	Limits
	Change  bool     `json:"change"` // false: the present ones are close enough
	Reasons []string `json:"reasons"`
}

// Instance is one row of a workload's instances.
type Instance struct {
	ID       string `json:"id"`
	Node     string `json:"node"`
	Phase    string `json:"phase"`
	Ready    bool   `json:"ready"`
	Stopping bool   `json:"stopping"`
	Revision int64  `json:"revision"`
	Reason   string `json:"reason"`       // what the worker last reported, or ""
	IP       string `json:"ip,omitempty"` // internal; left out until it is reported
	// CPUCores and MemoryBytes are left out when they are not known; 0
	// means that the instance uses nothing. ReportedAt is left out when it
	// was never reported, or the master is too old to say.
	CPUCores    *float64  `json:"cpuCores,omitempty"`
	MemoryBytes *uint64   `json:"memoryBytes,omitempty"`
	ReportedAt  time.Time `json:"reportedAt,omitzero"`
}

func instance(in sdk.Instance) Instance {
	x := Instance{ID: in.ID, Node: in.Node, Phase: in.Phase, Ready: in.Ready,
		Stopping: in.Stopping, Revision: in.Revision, Reason: in.Reason, IP: in.IP}
	if u := in.Usage; u != nil {
		x.CPUCores, x.MemoryBytes, x.ReportedAt = u.CPUCores, u.MemoryBytes, u.ReportedAt
	}
	return x
}

func (s *server) getWorkload(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, wl := s.workload(w, r, u)
	if wl == nil {
		return
	}
	out := WorkloadDetail{Workload: workload(*wl), Box: b.Name, Revision: b.Revision, Plugin: pluginBox(b.Name) || wl.Plugin != "", Items: make([]Instance, 0, len(wl.Instances))}
	for _, in := range wl.Instances {
		out.Items = append(out.Items, instance(in))
	}
	out.Scaling = wl.ScalingMode
	// These lists are of every Box.
	scalers, err := s.Cluster.ListAutoscalers(r.Context())
	if err != nil && !errors.Is(err, sdk.ErrNotFound) { // an older master has none
		clusterError(w, r, err)
		return
	}
	for _, a := range scalers {
		if a.Box == b.Name && a.Workload == wl.Name {
			out.Autoscaler = &Autoscaler{Min: a.MinReplicas, Max: a.MaxReplicas, Target: a.TargetCPUUtilization, Now: a.CPUUtilization}
		}
	}
	workloads, err := s.Cluster.ListWorkloads(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	for _, x := range workloads {
		if a := x.Recommendation; a != nil && x.Box == b.Name && x.Name == wl.Name {
			out.Advice = &Advice{Limits: Limits{a.Requests.CPUMillis, a.Limits.CPUMillis, a.Requests.MemBytes, a.Limits.MemBytes, wl.PIDs},
				Change: a.Resize, Reasons: append([]string{}, a.Reasons...)}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// workload returns the workload that the path names and its Box, or answers the
// request and returns nil.
func (s *server) workload(w http.ResponseWriter, r *http.Request, u auth.User) (*sdk.Box, *sdk.Workload) {
	b := s.box(w, r, u)
	if b == nil {
		return nil, nil
	}
	for i := range b.Workloads {
		if b.Workloads[i].Name == r.PathValue("workload") {
			return b, &b.Workloads[i]
		}
	}
	writeError(w, http.StatusNotFound, "not_found", "This Box has no such workload.")
	return nil, nil
}

func noBox(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "not_found", "There is no such Box, or you may not see it.")
}

// count counts instances as the master does in its lists: those being
// stopped are left out.
func count(instances []sdk.Instance) (placed, ready int) {
	for _, in := range instances {
		if in.Stopping {
			continue
		}
		placed++
		if in.Ready {
			ready++
		}
	}
	return placed, ready
}
