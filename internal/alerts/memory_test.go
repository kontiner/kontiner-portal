package alerts

import (
	"errors"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

func TestMemory(t *testing.T) {
	l := newLab(t)
	const start, end = "started workload_memory shop/web", "ended workload_memory shop/web"
	// use gives each instance its memory in tenths of a percent of the limit; -1
	// is not known.
	use := func(used ...int64) {
		l.web(len(used), make([]string, len(used))...)
		l.nodes.workloads[0].Limits.MemBytes = 1000
		l.nodes.boxes = []sdk.BoxSummary{{Name: "shop", Revision: 3, LastSucceededRevision: 3}}
		for i, u := range used {
			in := &l.nodes.instances[i]
			in.Phase, in.Ready, in.Usage = "Ready", true, &sdk.InstanceUsage{}
			if u >= 0 {
				in.Usage.MemoryBytes = new(uint64(u))
			}
		}
	}
	step := func(what string, used []int64, want ...string) {
		t.Helper()
		l.pass(15 * time.Second)
		use(used...)
		l.want(what, want...)
	}
	step("exactly 90%", []int64{100, 900})
	step("over 90%", []int64{100, 901}, start)
	step("still", []int64{990, 901})
	step("90% again", []int64{100, 900})
	step("above 85%", []int64{100, 851})
	step("one not known", []int64{100, -1})
	l.nodes.err = errors.New("down")
	l.want("the master is down")
	l.nodes.err = nil
	step("the master is back, one not known", []int64{-1, 100})
	use(100, 100, -1)
	l.nodes.workloads[0].Replicas = 2
	l.want("one more than wanted, not known")
	use(100, 100)
	l.nodes.instances = l.nodes.instances[:1]
	l.want("one is gone, and not yet replaced")
	use(100, 100)
	l.nodes.instances[1].Phase = "Failed"
	l.want("one failed")
	step("exactly 85%", []int64{100, 850}, end)

	// The limit must be the instance's own.
	l.pass(settle)
	step("the first of two", []int64{950, 100}, start)
	step("fine", []int64{100, 100}, end)
	use(950)
	l.nodes.boxes[0].LastSucceededRevision = 2
	l.want("the newest revision, still rolling out", start)
	step("fine", []int64{100}, end)
	use(950)
	l.nodes.workloads[0].Limits.MemBytes = 0
	l.want("no limit known")
	use(950)
	l.nodes.instances[0].Revision, l.nodes.boxes[0].LastSucceededRevision = 2, 2
	l.want("an older instance, which may have another limit")
	use(950)
	l.nodes.instances[0].Revision = 2
	l.want("an older instance that the newest revision kept", start)
	use(100)
	l.nodes.instances[0].Revision, l.nodes.boxes[0].LastSucceededRevision = 2, 2
	l.want("its limit is not sure any more")
	use(100)
	l.nodes.workloads[0].Limits.MemBytes, l.nodes.workloads[0].Requests.MemBytes = 0, 1000
	l.want("without a limit, the request is the cap", end)
	use(950)
	l.nodes.workloads[0].Limits.MemBytes, l.nodes.workloads[0].Requests.MemBytes = 0, 1000
	l.want("over the request", start)
	use()
	l.want("scaled to 0", end)
	use(950)
	l.want("again", start)
	l.nodes.workloads = nil
	l.want("removed", end)
}
