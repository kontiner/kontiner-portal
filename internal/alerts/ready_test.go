package alerts

import (
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

// web sets the only workload, shop/web: one instance per phase, on a node that
// reports.
func (l *lab) web(replicas int, phases ...string) {
	l.nodes.nodes = []sdk.Node{{Name: "a", LastHeartbeat: l.at}}
	l.nodes.workloads = []sdk.WorkloadSummary{{Box: "shop", Name: "web", Replicas: replicas, Revision: 3}}
	l.nodes.instances = nil
	for i, p := range phases {
		l.nodes.instances = append(l.nodes.instances, sdk.Instance{ID: "web-" + strconv.Itoa(i), Box: "shop", Workload: "web", Node: "a", Revision: 3, Phase: p, Ready: p == "Ready"})
	}
}

func TestReady(t *testing.T) {
	l := newLab(t)
	const start, end = "started workload_ready shop/web", "ended workload_ready shop/web"
	step := func(what string, d time.Duration, phases []string, want ...string) {
		t.Helper()
		l.pass(d)
		l.web(2, phases...)
		l.want(what, want...)
	}
	full, one := []string{"Ready", "Ready"}, []string{"Ready", "Running"}
	step("fine", 0, full)
	step("one short", 0, one)
	step("just before 5 minutes", 5*time.Minute-time.Second, one)
	step("recovers", 0, full)
	step("short again: a new count", time.Second, one)
	step("4:59 of the new count", 5*time.Minute-time.Second, one)
	step("5 minutes in a row", time.Second, one, start)
	step("still", time.Hour, one)
	step("fewer", time.Minute, nil)
	step("all ready", time.Second, full, end)

	// Of an instance on a silent node, nobody knows that it is ready.
	step("short", 0, one)
	step("short for long", 5*time.Minute, one, start)
	l.web(2, full...)
	l.nodes.nodes[0].LastHeartbeat = l.at.Add(-sdk.HeartbeatGrace - time.Second)
	l.want("the ready ones are on a silent node")
	l.nodes.err = errors.New("down")
	l.want("the master is down")
	l.nodes.err = nil
	l.web(2, full...)
	l.nodes.instances[1].Stopping = true
	l.want("one of them stops")
	step("ready for sure", 0, full, end)

	for range 2 {
		l.web(2, full...)
		l.nodes.nodes[0].LastHeartbeat = l.at.Add(-time.Minute)
		l.want("ready before the node went silent: that is another alert")
		l.pass(4 * time.Minute)
	}

	// The count starts again after a time that nobody saw.
	step("short", 0, one)
	l.nodes.err = errors.New("down")
	l.pass(10 * time.Minute)
	l.want("down")
	l.nodes.err = nil
	step("back", settle, one)
	step("not 5 minutes since", 5*time.Minute-time.Second, one)
	step("now they are", time.Second, one, start)
	l.web(0)
	l.want("scaled to 0", end)
	step("short", 0, one)
	step("short for long", 5*time.Minute, one, start)
	l.nodes.workloads = nil
	l.want("removed", end)
}
