package alerts

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

func TestOutOfMemory(t *testing.T) {
	l := newLab(t)
	const start, end = "started workload_oom shop/web", "ended workload_oom shop/web"
	set, _ := l.Settings(t.Context()) // no alert about readiness in between
	l.save(Change{SilentMinutes: 5, DiskPercent: 85, CertificateDays: 60, ReadyMinutes: 1440, MemoryPercent: 90, Mail: set.Mail})
	kill := []sdk.LogLine{{Stream: "event", Text: "started: image web"}, {Stream: "event", Text: "killed: out of memory (limit 64Mi; killed by SIGKILL)"}}
	l.nodes.logs = map[string][]sdk.LogLine{
		"web-1": {{Stream: "event", Text: "exited unexpectedly (exited with code 1)"}, {Stream: "stdout", Text: "killed: out of memory"}},
	}
	l.web(2, "Ready", "Failed")
	l.want("failed for another reason, and a program that only says so")
	reads := l.nodes.reads
	l.want("the same")
	if l.nodes.reads != reads {
		t.Error("read the same log again")
	}

	l.web(2, "Failed", "Ready") // web-0
	l.want("its log cannot be read")
	l.nodes.logs["web-0"] = kill
	l.want("killed", start)
	if a, _ := l.Active(t.Context()); len(a) != 1 || a[0].Detail != "Instance web-0 was killed: out of memory (limit 64Mi; killed by SIGKILL)" {
		t.Errorf("detail: %+v", a)
	}
	for range 100 {
		l.pass(15 * time.Second)
		l.web(2, "Failed", "Ready")
		l.want("the same kill, still listed")
	}
	l.restart()
	l.pass(settle)
	l.web(2, "Failed", "Ready")
	l.want("the same kill after a restart")

	l.web(2, "Ready", "Ready")
	l.pass(quiet - time.Second)
	l.web(2, "Ready", "Ready")
	l.want("replaced, not long enough ago")
	l.web(2, "Ready", "Ready", "Failed") // web-2
	l.nodes.logs["web-2"] = kill
	l.want("another kill in that time")
	l.pass(quiet - time.Second)
	l.web(2, "Ready", "Ready")
	l.want("the time counts from the last kill")
	l.pass(time.Second)
	l.web(2, "Ready", "Running")
	l.want("not all are ready")
	l.web(2, "Ready", "Ready")
	l.nodes.nodes[0].LastHeartbeat = l.at.Add(-time.Minute)
	l.want("the node is silent")
	l.nodes.err = errors.New("down")
	l.want("the master is down")
	l.nodes.err = nil
	delete(l.nodes.logs, "web-3")
	l.web(2, "Ready", "Ready", "Ready", "Failed") // web-3
	l.want("another failure whose log cannot be read")
	l.web(2, "Ready", "Ready")
	l.want("quiet", end)

	l.pass(settle)
	l.web(1, "Failed")
	l.nodes.logs["web-0"] = kill
	l.want("a new kill", start)
	l.restart()
	l.pass(settle)
	l.web(1, "Ready")
	l.want("replaced while the portal restarted, not long ago")
	l.nodes.workloads, l.nodes.instances = nil, nil
	l.want("removed", end)
}

func TestOutOfMemoryCronJob(t *testing.T) {
	l := newLab(t)
	const start, end = "started workload_oom shop/report", "ended workload_oom shop/report"
	kill := []sdk.LogLine{{Stream: "event", Text: "killed: out of memory (limit 64Mi; killed by SIGKILL)"}}
	l.nodes.logs = map[string][]sdk.LogLine{"r-0": kill, "r-2": kill, "r-3": {}}
	runs := func(phases ...string) {
		l.nodes.instances = nil
		for i, p := range phases {
			in := sdk.Instance{ID: "r-" + strconv.Itoa(i), Box: "shop", Workload: "report", Phase: p, CreatedAt: l.at.Add(time.Duration(i) * time.Minute)}
			if i%2 == 0 { // in no order
				l.nodes.instances = append(l.nodes.instances, in)
			} else {
				l.nodes.instances = append([]sdk.Instance{in}, l.nodes.instances...)
			}
		}
	}
	runs("Failed", "Succeeded")
	l.want("an old kill")
	runs("Failed", "Succeeded", "Failed")
	l.want("the newest run", start)
	runs("Failed", "Succeeded", "Failed", "Running")
	l.want("the next one runs")
	runs("Failed", "Succeeded", "Failed", "Failed")
	l.want("it fails for another reason")
	runs("Failed", "Succeeded", "Failed", "Failed", "Succeeded")
	l.want("a run succeeds", end)
}

// One check reads only so many logs, and the next one goes on.
func TestOutOfMemoryManyLogs(t *testing.T) {
	l := newLab(t)
	phases := make([]string, maxLogs+5)
	l.nodes.logs = map[string][]sdk.LogLine{}
	for i := range phases {
		phases[i] = "Failed"
		l.nodes.logs["web-"+strconv.Itoa(i)] = nil
	}
	l.web(len(phases), phases...)
	for _, want := range []int{maxLogs, maxLogs + 5, maxLogs + 5} {
		if l.check(); l.nodes.reads != want {
			t.Errorf("%d logs read, want %d", l.nodes.reads, want)
		}
	}
}
