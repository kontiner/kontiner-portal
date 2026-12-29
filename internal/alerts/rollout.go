package alerts

import (
	"context"
	"strings"

	"github.com/savana-id/kontiner/sdk"
)

// rollouts looks at the last change of each Box. One that goes on or was aborted
// says nothing: only a change that succeeds ends the alert.
func (s *Service) rollouts(ctx context.Context, st state, going map[key]Alert) map[key]finding {
	out := map[key]finding{}
	for _, b := range st.boxes {
		k := key{RolloutFailed, b.Name}
		switch b.LastOperationPhase {
		case sdk.PhaseSucceeded:
			out[k] = finding{over: true, detail: "The last change of the Box succeeded."}
		case sdk.PhaseFailed:
			f := finding{bad: true, detail: "The last change of the Box failed."}
			if _, on := going[k]; !on {
				if r, err := s.cluster.OperationResult(ctx, b.LastOperation); err == nil && r.Reason != "" {
					f.detail = "The last change of the Box failed: " + short(r.Reason)
				}
			}
			out[k] = f
		}
	}
	return out
}

// short keeps a text from the cluster to a size for a message.
func short(s string) string {
	if r := []rune(strings.ToValidUTF8(s, "")); len(r) > 500 {
		return string(r[:500]) + "…"
	}
	return s
}
