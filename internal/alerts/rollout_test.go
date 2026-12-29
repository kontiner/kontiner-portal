package alerts

import (
	"errors"
	"strings"
	"testing"

	"github.com/savana-id/kontiner/sdk"
)

func TestRollout(t *testing.T) {
	l := newLab(t)
	const start, end = "started rollout_failed shop", "ended rollout_failed shop"
	step := func(what, op, phase string, want ...string) {
		t.Helper()
		l.nodes.boxes = []sdk.BoxSummary{{Name: "shop", LastOperation: op, LastOperationPhase: phase}}
		l.want(what, want...)
	}
	l.nodes.reasons = map[string]string{"op-2": "instance web-1 failed: " + strings.Repeat("é", 600)}
	step("no change yet", "", "")
	step("succeeds", "op-1", sdk.PhaseSucceeded)
	step("goes on", "op-2", "Running")
	step("fails", "op-2", sdk.PhaseFailed, start)
	if a, _ := l.Active(t.Context()); len(a) != 1 || !strings.HasPrefix(a[0].Detail, "The last change of the Box failed: instance web-1 failed: é") || len([]rune(a[0].Detail)) > 560 {
		t.Errorf("detail: %+v", a)
	}
	step("still", "op-2", sdk.PhaseFailed)
	l.restart()
	l.pass(settle)
	step("after a restart", "op-2", sdk.PhaseFailed)
	step("another try", "op-3", "Running")
	step("which fails too", "op-3", sdk.PhaseFailed)
	step("one that is aborted", "op-4", sdk.PhaseAborted)
	step("not known any more", "", "")
	l.nodes.err = errors.New("down")
	step("the master is down", "op-5", sdk.PhaseSucceeded)
	l.nodes.err = nil
	step("succeeds", "op-5", sdk.PhaseSucceeded, end)
	l.pass(settle)
	step("aborted by a user", "op-6", sdk.PhaseAborted)
	step("fails, and the reason cannot be read", "op-7", sdk.PhaseFailed, start)
	l.nodes.boxes = nil
	l.want("the Box is deleted", end)
}
