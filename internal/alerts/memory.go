package alerts

import (
	"fmt"

	"github.com/savana-id/kontiner/sdk"
)

// memoryMargin is margin for memory, which goes up and down more than a disk.
const memoryMargin = 5

// memory looks for workloads with an instance that is near its memory limit.
// CronJob runs are left out: the master does not list their limits.
func memory(st state, set Settings) map[key]finding {
	out := map[key]finding{}
	for _, wl := range st.workloads {
		// Without a memory limit, Kontiner caps an instance at its request.
		limit := wl.Limits.MemBytes
		if limit <= 0 {
			limit = wl.Requests.MemBytes
		}
		var most float64
		var which string
		known, unknown := 0, false
		for _, in := range st.instances {
			if in.Box != wl.Box || in.Workload != wl.Name || in.Stopping || ended(in) {
				continue
			}
			if limit <= 0 || in.Usage == nil || in.Usage.MemoryBytes == nil || !st.sameLimit(in, wl) {
				unknown = true
				continue
			}
			known++
			if used := 100 * float64(*in.Usage.MemoryBytes) / float64(limit); which == "" || used > most {
				most, which = used, in.ID
			}
		}
		f := finding{
			bad: known > 0 && most > float64(set.MemoryPercent),
			// An instance that is gone or not measured may be the one it was about.
			over:   !unknown && known >= wl.Replicas && most <= float64(set.MemoryPercent-memoryMargin),
			detail: "No instance is meant to run.",
		}
		if known > 0 {
			f.detail = fmt.Sprintf("Instance %s uses %.1f%% of its memory limit; the alert is at %d%%.", which, most, set.MemoryPercent)
		}
		out[key{WorkloadMemory, wl.Box + "/" + wl.Name}] = f
	}
	return out
}

// ended reports whether nothing runs in the instance any more.
func ended(in sdk.Instance) bool {
	return in.Phase == "Failed" || in.Phase == "Stopped" || in.Phase == "Succeeded"
}

// sameLimit reports whether the instance is sure to have the limits of wl,
// which are those of the newest revision. An instance of an earlier one has
// them too once the newest is rolled out: otherwise it would be replaced.
func (st state) sameLimit(in sdk.Instance, wl sdk.WorkloadSummary) bool {
	if in.Revision == wl.Revision {
		return true
	}
	for _, b := range st.boxes {
		if b.Name == wl.Box {
			return b.Revision == wl.Revision && b.LastSucceededRevision == wl.Revision
		}
	}
	return false
}
