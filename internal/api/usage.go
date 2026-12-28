package api

import (
	"slices"

	"github.com/savana-id/kontiner/sdk"
)

// Usage is what a workload's instances use of the CPU, in cores, or of the
// memory, in bytes, beside what all its replicas may.
type Usage struct {
	// Used is the sum over the instances whose use is known, and left out
	// when none is. Partial says that some are missing from it.
	Used    *float64 `json:"used,omitempty"`
	Partial bool     `json:"partial"`
	// Requested and Limit are for all replicas. Limit is left out when there
	// is none.
	Requested float64  `json:"requested"`
	Limit     *float64 `json:"limit,omitempty"`
}

// ended are the phases of an instance whose process is gone: it uses
// nothing, whatever its worker measured.
var ended = []string{"Failed", "Stopped", "Succeeded"}

func usage(wl sdk.Workload) (cpu, memory Usage) {
	running, cpus, mems := 0, []float64{}, []float64{}
	for _, in := range wl.Instances {
		if slices.Contains(ended, in.Phase) {
			continue
		}
		running++ // also one being stopped, whose use is not measured
		if in.Usage == nil {
			continue
		}
		if c := in.Usage.CPUCores; c != nil {
			cpus = append(cpus, *c)
		}
		if m := in.Usage.MemoryBytes; m != nil {
			mems = append(mems, float64(*m))
		}
	}
	all := func(perReplica int64) float64 { return float64(perReplica * int64(wl.Replicas)) }
	cpu, memory = sum(running, cpus), sum(running, mems)
	cpu.Requested, memory.Requested = all(wl.Requests.CPUMillis)/1000, all(wl.Requests.MemBytes)
	if l := wl.Limits.CPUMillis; l > 0 {
		cpu.Limit = new(all(l) / 1000)
	}
	// Without a memory limit, Kontiner caps an instance at its request.
	if l := max(wl.Limits.MemBytes, wl.Requests.MemBytes); l > 0 {
		memory.Limit = new(all(l))
	}
	return cpu, memory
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
