package alerts

import (
	"context"
	"strings"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

const (
	// quiet is how long a workload must run without another kill.
	quiet = 10 * time.Minute
	// maxLogs is how many logs one check reads.
	maxLogs = 20
	// killed begins the note that the worker writes to the instance's log.
	killed = "killed: out of memory"
)

// outOfMemory looks for instances that were killed for using too much memory.
// The master lists the last kill of each workload, also after it replaced the
// instance. The log of a failed instance says so too: that is all there is for
// the runs of CronJobs, and for a master or a worker that is too old.
func (s *Service) outOfMemory(ctx context.Context, st state, going map[key]Alert, now time.Time) map[key]finding {
	workloads := map[string]sdk.WorkloadSummary{}
	for _, wl := range st.workloads {
		workloads[wl.Box+"/"+wl.Name] = wl
	}
	of := map[string][]sdk.Instance{}
	listed := map[string]bool{}
	for _, in := range st.instances {
		name := in.Box + "/" + in.Workload
		listed[in.ID] = true
		if _, ok := workloads[name]; !ok && len(of[name]) > 0 {
			if in.CreatedAt.After(of[name][0].CreatedAt) {
				of[name][0] = in // of a CronJob, only the newest run counts
			}
			continue
		}
		of[name] = append(of[name], in)
	}
	for name := range s.ooms {
		if _, ok := workloads[name]; !ok {
			delete(s.ooms, name)
		}
	}
	for id := range s.logs {
		if !listed[id] {
			delete(s.logs, id)
		}
	}

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	left := maxLogs
	out := map[key]finding{}
	check := func(name string, list []sdk.Instance) {
		k := key{WorkloadOOM, name}
		unread := false
		for _, in := range list {
			if in.Phase != "Failed" {
				continue
			}
			note, known := s.logs[in.ID]
			if !known && left > 0 {
				left--
				if note, known = s.killNote(ctx, in.ID); known {
					s.logs[in.ID] = note
				}
			}
			if note != "" {
				s.kills[name] = now
				out[k] = finding{bad: true, detail: "Instance " + in.ID + " was " + note}
				return
			}
			unread = unread || !known
		}
		if detail := s.listedKill(name, workloads[name].LastOOM, now); detail != "" {
			out[k] = finding{bad: true, detail: detail}
			return
		}
		a, on := going[k]
		if !on || unread {
			return
		}
		if wl, ok := workloads[name]; !ok {
			if len(list) > 0 && list[0].Phase == "Succeeded" {
				out[k] = finding{over: true, detail: "The last run of the CronJob succeeded."}
			}
		} else {
			last := a.StartedAt
			if t := s.kills[name]; t.After(last) {
				last = t
			}
			if ready, _ := st.readyOf(wl, now); ready >= wl.Replicas && now.Sub(last) >= quiet {
				out[k] = finding{over: true, detail: "All instances are ready, and no other kill was seen for 10 minutes."}
				delete(s.kills, name)
			}
		}
	}
	for name, list := range of {
		check(name, list)
	}
	for name := range workloads {
		if of[name] == nil {
			check(name, nil)
		}
	}
	return out
}

// listedKill describes the last kill of a workload if it was not long ago. That
// goes by the master's clock, so one that was not listed at the check before is
// always new.
func (s *Service) listedKill(name string, last *sdk.OOMKill, now time.Time) string {
	id := ""
	if last != nil {
		id = last.Instance
	}
	before, known := s.ooms[name]
	s.ooms[name] = id
	if last == nil {
		return ""
	}
	at := last.ReportedAt
	if known && before != id || at.After(now) {
		at = now
	}
	if at.After(s.kills[name]) {
		s.kills[name] = at
	}
	if now.Sub(s.kills[name]) >= quiet {
		return ""
	}
	return "Instance " + id + " was " + killed + "."
}

// killNote returns what the log of an ended instance says about a kill, "" for
// none, and whether the log could be read.
func (s *Service) killNote(ctx context.Context, id string) (string, bool) {
	l, err := s.cluster.Logs(ctx, sdk.LogOptions{Instance: id, Limit: 100})
	if err != nil || len(l.Errors) > 0 {
		return "", false
	}
	for _, line := range l.Lines {
		// What the program itself prints has another stream.
		if line.Stream == "event" && strings.HasPrefix(line.Text, killed) {
			return short(line.Text), true
		}
	}
	return "", true
}
