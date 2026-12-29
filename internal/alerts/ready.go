package alerts

import (
	"fmt"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

// ready looks for workloads that had too few ready instances the whole time.
func (s *Service) ready(st state, set Settings, now time.Time) map[key]finding {
	out, short := map[key]finding{}, map[string]time.Time{}
	for _, wl := range st.workloads {
		name := wl.Box + "/" + wl.Name
		ready, stale := st.readyOf(wl, now)
		detail := fmt.Sprintf("%d of %d instances are ready.", ready, wl.Replicas)
		switch {
		case ready >= wl.Replicas:
			out[key{WorkloadReady, name}] = finding{over: true, detail: detail}
		case ready+stale < wl.Replicas:
			since, ok := s.short[name]
			if !ok {
				since = now
			}
			short[name] = since
			out[key{WorkloadReady, name}] = finding{bad: now.Sub(since) >= time.Duration(set.ReadyMinutes)*time.Minute,
				detail: fmt.Sprintf("Only %d of %d instances are ready, for at least %d min.", ready+stale, wl.Replicas, set.ReadyMinutes)}
		}
	}
	s.short = short
	return out
}

// readyOf counts the ready instances. The master keeps the last word of a node
// that went silent: those that it called ready are stale, and may not be.
func (st state) readyOf(wl sdk.WorkloadSummary, now time.Time) (ready, stale int) {
	reports := map[string]bool{}
	for _, n := range st.nodes {
		reports[n.Name] = now.Sub(n.LastHeartbeat) <= sdk.HeartbeatGrace
	}
	for _, in := range st.instances {
		if in.Box != wl.Box || in.Workload != wl.Name || in.Stopping || !in.Ready {
			continue
		}
		if reports[in.Node] {
			ready++
		} else {
			stale++
		}
	}
	return ready, stale
}
