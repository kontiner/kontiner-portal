package api

import (
	"slices"

	"github.com/savana-id/kontiner/sdk"
)

// Usage is what the instances of a workload, or of all workloads of a Box,
// use of the CPU, in cores, or of the memory, in bytes, beside what all
// replicas may. CronJob runs are not counted.
type Usage struct {
	// Used is the sum over the instances whose use is known, and left out
	// when none is. Partial says that some are missing from it.
	Used    *float64 `json:"used,omitempty"`
	Partial bool     `json:"partial"`
	// Requested and Limit are for all replicas. Requested is left out when
	// the master is too old to say. Limit is left out then too, and when a
	// workload has none.
	Requested *float64 `json:"requested,omitempty"`
	Limit     *float64 `json:"limit,omitempty"`
}

// ended are the phases of an instance whose process is gone: it uses
// nothing, whatever its worker measured.
var ended = []string{"Failed", "Stopped", "Succeeded"}

// load collects what one workload, or several, use and may use.
type load struct {
	running                  int
	cpus, mems               []float64
	cpuRequest, cpuLimit     int64
	memRequest, memLimit     int64
	cpuUnlimited, noRequests bool
}

func (l *load) instance(in sdk.Instance) {
	if slices.Contains(ended, in.Phase) {
		return
	}
	l.running++ // also one being stopped, whose use is not measured
	if in.Usage == nil {
		return
	}
	if c := in.Usage.CPUCores; c != nil {
		l.cpus = append(l.cpus, *c)
	}
	if m := in.Usage.MemoryBytes; m != nil {
		l.mems = append(l.mems, float64(*m))
	}
}

func (l *load) workload(replicas int, requests, limits sdk.Resources) {
	if requests == (sdk.Resources{}) {
		l.noRequests = true // every workload has requests
	}
	n := int64(replicas)
	l.cpuRequest += n * requests.CPUMillis
	l.memRequest += n * requests.MemBytes
	l.cpuLimit += n * limits.CPUMillis
	// Without a memory limit, Kontiner caps an instance at its request.
	l.memLimit += n * max(limits.MemBytes, requests.MemBytes)
	if limits.CPUMillis == 0 && n > 0 {
		l.cpuUnlimited = true
	}
}

func (l *load) usage() (cpu, memory Usage) {
	cpu, memory = sum(l.running, l.cpus), sum(l.running, l.mems)
	if l.noRequests {
		return cpu, memory
	}
	cpu.Requested, memory.Requested = new(float64(l.cpuRequest)/1000), new(float64(l.memRequest))
	if !l.cpuUnlimited {
		cpu.Limit = new(float64(l.cpuLimit) / 1000)
	}
	memory.Limit = new(float64(l.memLimit))
	return cpu, memory
}

// usage is of the given workloads together.
func usage(workloads ...sdk.Workload) (cpu, memory Usage) {
	var l load
	for _, wl := range workloads {
		l.workload(wl.Replicas, wl.Requests, wl.Limits)
		for _, in := range wl.Instances {
			l.instance(in)
		}
	}
	return l.usage()
}

func sum(running int, known []float64) Usage {
	if running > 0 && len(known) == 0 {
		return Usage{}
	}
	var n float64
	for _, k := range known {
		n += k
	}
	return Usage{Used: &n, Partial: len(known) < running}
}
