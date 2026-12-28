package api

import (
	"net/http"
	"strconv"

	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/auth"
)

// activityPage is how many entries one answer holds.
const activityPage = 50

// ActivityList is the answer of GET /api/activity[?user=NAME][&before=ID].
type ActivityList struct {
	Items []audit.Entry `json:"items"`
	// More: there are older entries; ask with before set to the last ID.
	More bool `json:"more"`
}

func (s *server) activity(w http.ResponseWriter, r *http.Request, _ auth.User) {
	q := r.URL.Query()
	var before int64
	if v := q.Get("before"); v != "" {
		var err error
		if before, err = strconv.ParseInt(v, 10, 64); err != nil || before < 0 {
			writeError(w, http.StatusBadRequest, "invalid", "before must be the ID of an entry.")
			return
		}
	}
	items, err := s.Log.List(r.Context(), activityPage+1, before, q.Get("user"))
	if err != nil {
		sessionError(w, r, err)
		return
	}
	more := len(items) > activityPage
	writeJSON(w, http.StatusOK, ActivityList{items[:min(len(items), activityPage)], more})
}
