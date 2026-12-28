package api

import (
	"log"
	"net/http"
	"time"

	"github.com/savana-id/kontiner-portal/internal/auth"
	"github.com/savana-id/kontiner-portal/internal/prometheus"
)

const (
	historyRange = time.Hour
	historyStep  = 30 * time.Second
)

// UsageHistory is the answer of GET /api/boxes/{box}/usage: the last hour of
// the Box's workloads, without CronJob runs, as in Box.CPU.
type UsageHistory struct {
	// On is false when the portal has no Prometheus. The rest is then empty.
	On bool `json:"on"`
	// Start is the time of the first value; the others follow every Step
	// seconds.
	Start  time.Time   `json:"start,omitzero"`
	Step   int         `json:"step"`
	CPU    UsageSeries `json:"cpu"`
	Memory UsageSeries `json:"memory"`
}

// UsageSeries is CPU cores or bytes of memory over time.
type UsageSeries struct {
	// Values has null where the use is not known, and 0 where nothing ran.
	Values []*float64 `json:"values"`
	// Partial are the indexes of values that some instances are missing from.
	Partial []int `json:"partial"`
}

func (s *server) usageHistory(w http.ResponseWriter, r *http.Request, u auth.User) {
	b := s.box(w, r, u)
	if b == nil {
		return
	}
	if s.History == nil {
		writeJSON(w, http.StatusOK, UsageHistory{CPU: usageSeries(prometheus.Series{}), Memory: usageSeries(prometheus.Series{})})
		return
	}
	end := time.Now().UTC().Truncate(historyStep) // so that the points stay in place between two calls
	at := prometheus.Range{Start: end.Add(-historyRange), End: end, Step: historyStep}
	cpu, memory, err := s.History.Box(r.Context(), b.Name, at)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
			writeError(w, http.StatusBadGateway, "history_unavailable", "The usage history is not available: Prometheus did not answer as expected.")
		}
		return
	}
	writeJSON(w, http.StatusOK, UsageHistory{On: true, Start: at.Start, Step: int(historyStep / time.Second), CPU: usageSeries(cpu), Memory: usageSeries(memory)})
}

func usageSeries(s prometheus.Series) UsageSeries {
	return UsageSeries{Values: append([]*float64{}, s.Values...), Partial: append([]int{}, s.Partial...)}
}
