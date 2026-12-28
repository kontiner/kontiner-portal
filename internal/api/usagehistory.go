package api

import (
	"log"
	"net/http"
	"net/url"
	"slices"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/auth"
	"github.com/savana-id/kontiner-portal/internal/prometheus"
)

// maxRange is the longest time that one answer covers. Prometheus keeps
// about as much.
const maxRange = 15 * 24 * time.Hour

var ranges = map[string]time.Duration{"1h": time.Hour, "6h": 6 * time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour}

// usageRange reads ?range=1h, 6h, 24h, or 7d, up to now, or ?from=TIME&to=TIME.
// Without any, it is the last hour. problem says what is wrong with it.
func usageRange(q url.Values, now time.Time) (r prometheus.Range, problem string) {
	if q.Has("from") || q.Has("to") {
		from, err := time.Parse(time.RFC3339, q.Get("from"))
		to, err2 := time.Parse(time.RFC3339, q.Get("to"))
		switch {
		case q.Has("range"):
			return r, "Choose a range or a start and an end, not both."
		case err != nil || err2 != nil:
			return r, "The range needs a start and an end."
		case !from.Before(to):
			return r, "The start must be before the end."
		case to.Sub(from) > maxRange:
			return r, "The range can be at most 15 days."
		case to.After(now.Add(time.Minute)): // the browser's clock can be ahead
			return r, "The end must not be in the future."
		}
		return prometheus.Between(from, to), ""
	}
	span := time.Hour
	if q.Has("range") {
		var ok bool
		if span, ok = ranges[q.Get("range")]; !ok {
			return r, "The range must be 1h, 6h, 24h, or 7d."
		}
	}
	return prometheus.Between(now.Truncate(prometheus.Resolution).Add(-span), now), ""
}

// UsageHistory is the answer of GET /api/boxes/{box}/usage, of the Box's
// workloads without CronJob runs, as in Box.CPU, and of the same under
// /workloads/{workload} and /instances/{instance}. That of
// GET /api/nodes/{node}/usage is of the whole host, and that of
// GET /api/boxes/{box}/volumes/{volume}/usage of one volume. See usageRange.
type UsageHistory struct {
	// On is false when the portal has no Prometheus. The rest is then empty.
	On bool `json:"on"`
	// Looking says that the portal looks for the one of the cluster and turns
	// this on by itself.
	Looking bool `json:"looking,omitempty"`
	// Start is the time of the first value; the others follow every Step
	// seconds.
	Start time.Time `json:"start,omitzero"`
	Step  int       `json:"step"`
	// Averaged says that each value is the average of the Step before it.
	Averaged bool `json:"averaged"`
	// A volume has only Disk, and only it and a node have that.
	CPU    UsageSeries `json:"cpu,omitzero"`
	Memory UsageSeries `json:"memory,omitzero"`
	Disk   UsageSeries `json:"disk,omitzero"`
}

// UsageSeries is CPU cores or bytes of memory or disk over time.
type UsageSeries struct {
	// Values has null where the use is not known, and 0 where nothing ran. For
	// an instance, a node, and a volume, both are null.
	Values []*float64 `json:"values"`
	// Partial are the indexes of values that some instances are missing from.
	Partial []int `json:"partial"`
}

func (s *server) boxUsage(w http.ResponseWriter, r *http.Request, u auth.User) {
	if b := s.box(w, r, u); b != nil {
		s.usageHistory(w, r, func(at prometheus.Range) (prometheus.Usage, error) {
			return s.History.Client().Usage(r.Context(), b.Name, "", at)
		})
	}
}

func (s *server) workloadUsage(w http.ResponseWriter, r *http.Request, u auth.User) {
	if b, wl := s.workload(w, r, u); wl != nil {
		s.usageHistory(w, r, func(at prometheus.Range) (prometheus.Usage, error) {
			return s.History.Client().Usage(r.Context(), b.Name, wl.Name, at)
		})
	}
}

func (s *server) instanceUsage(w http.ResponseWriter, r *http.Request, u auth.User) {
	if b, in := s.instance(w, r, u); in != nil {
		s.usageHistory(w, r, func(at prometheus.Range) (prometheus.Usage, error) {
			return s.History.Client().Instance(r.Context(), b.Name, in.ID, at)
		})
	}
}

func (s *server) nodeUsage(w http.ResponseWriter, r *http.Request, _ auth.User) {
	nodes, err := s.Cluster.ListNodes(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	name := r.PathValue("node")
	if !slices.ContainsFunc(nodes, func(n sdk.Node) bool { return n.Name == name }) {
		writeError(w, http.StatusNotFound, "not_found", "There is no such node.")
		return
	}
	s.usageHistory(w, r, func(at prometheus.Range) (prometheus.Usage, error) {
		return s.History.Client().Node(r.Context(), name, at)
	})
}

func (s *server) volumeUsage(w http.ResponseWriter, r *http.Request, u auth.User) {
	b := s.box(w, r, u)
	if b == nil {
		return
	}
	volumes, err := s.Cluster.ListVolumes(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	name := r.PathValue("volume")
	i := slices.IndexFunc(volumes, func(v sdk.Volume) bool { return v.Box == b.Name && v.Name == name })
	if i < 0 {
		writeError(w, http.StatusNotFound, "not_found", "This Box has no such volume.")
		return
	}
	s.usageHistory(w, r, func(at prometheus.Range) (prometheus.Usage, error) {
		return s.History.Client().Volume(r.Context(), name, volumeNode(volumes[i]), at)
	})
}

// volumeNode is the node of the copy that is the volume, as in the master's
// current usage: the owner's, or the only one. It is "" when that is not known.
func volumeNode(v sdk.Volume) string {
	if v.Owner == "" && len(v.Nodes) == 1 {
		return v.Nodes[0]
	}
	return v.Owner
}

// usageHistory answers with what ask returns. The caller has checked that the
// user may see it. ask is not called without Prometheus.
func (s *server) usageHistory(w http.ResponseWriter, r *http.Request, ask func(prometheus.Range) (prometheus.Usage, error)) {
	at, problem := usageRange(r.URL.Query(), time.Now())
	if problem != "" {
		writeError(w, http.StatusBadRequest, "invalid", problem)
		return
	}
	if s.History.Client() == nil {
		writeJSON(w, http.StatusOK, UsageHistory{Looking: s.History.Looking()})
		return
	}
	u, err := ask(at)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
			writeError(w, http.StatusBadGateway, "history_unavailable", "The usage history is not available: Prometheus did not answer as expected.")
		}
		return
	}
	writeJSON(w, http.StatusOK, UsageHistory{On: true, Start: at.Start, Step: int(at.Step / time.Second), Averaged: at.Averaged(),
		CPU: usageSeries(u.CPU), Memory: usageSeries(u.Memory), Disk: usageSeries(u.Disk)})
}

func usageSeries(s prometheus.Series) UsageSeries {
	if s.Values == nil { // not asked for
		return UsageSeries{}
	}
	return UsageSeries{Values: append([]*float64{}, s.Values...), Partial: append([]int{}, s.Partial...)}
}
