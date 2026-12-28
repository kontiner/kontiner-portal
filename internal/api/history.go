package api

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

// One answer has up to revisionsPerPage revisions. To find them, it looks at
// about maxSearched, searchedPerPage at a time.
const (
	revisionsPerPage = 50
	searchedPerPage  = 200
	maxSearched      = 1000
)

// History is the answer of GET /api/boxes/{box}/revisions[?before=REVISION],
// newest first. See historyFilter for which ones.
type History struct {
	Items []Revision `json:"items"`
	// Next is the before of the following page, 0 on the last one. A page can
	// have few or no Items and still a Next: then older ones may match.
	Next int64 `json:"next"`
}

// Revision is one row of a Box's history.
type Revision struct {
	Revision      int64     `json:"revision"`
	CreatedAt     time.Time `json:"createdAt"`
	Current       bool      `json:"current"`
	LastSucceeded bool      `json:"lastSucceeded"`
	// Caller is a certificate's role and name, or a part of Kontiner. It
	// and the following ones are "" when they are not known.
	Caller       string   `json:"caller"`
	Action       string   `json:"action"` // apply, change, restart, or rollback
	RolledBackTo int64    `json:"rolledBackTo,omitempty"`
	Phase        string   `json:"phase"` // of the rollout
	Reason       string   `json:"reason"`
	Changes      []Change `json:"changes"`
}

// Change is what a revision did to one member of the Box.
type Change struct {
	Kind   string  `json:"kind"`
	Name   string  `json:"name"`
	Change string  `json:"change"` // added, removed, or changed
	Fields []Field `json:"fields"`
}

// Field is a field that changed. From and To are only set for those in
// shownFields.
type Field struct {
	Name string `json:"name"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// shownFields are the fields whose values viewers may see. Any other can
// hold something private, as environment variables and arguments do, so its
// values are dropped here whatever the cluster sends.
var shownFields = map[string]bool{"image": true, "replicas": true, "job.image": true}

func (s *server) history(w http.ResponseWriter, r *http.Request, u auth.User) {
	b := s.box(w, r, u)
	if b == nil {
		return
	}
	q := r.URL.Query()
	var before int64
	if v := q.Get("before"); v != "" {
		var err error
		if before, err = strconv.ParseInt(v, 10, 64); err != nil || before < 1 {
			writeError(w, http.StatusBadRequest, "invalid", "The revision to start from must be a positive number.")
			return
		}
	}
	f, problem := historyFilter(q)
	if problem != "" {
		writeError(w, http.StatusBadRequest, "invalid", problem)
		return
	}
	out := History{Items: []Revision{}}
	// Most often the first page is enough. Else, look on in larger steps.
	o := sdk.RevisionOptions{Before: before, Limit: revisionsPerPage}
	for looked := 0; ; o.Limit = searchedPerPage {
		page, ok := s.revisions(w, r, b.Name, o)
		if !ok {
			return
		}
		out.Next = page.Next
		for _, v := range page.Items {
			if !f.from.IsZero() && v.CreatedAt.Before(f.from) { // and so are all older ones
				out.Next = 0
				break
			}
			if !f.match(v) {
				continue
			}
			if n := len(out.Items); n == revisionsPerPage { // one more than fits
				out.Next = out.Items[n-1].Revision
				break
			}
			out.Items = append(out.Items, revision(v))
		}
		looked += len(page.Items)
		if len(out.Items) >= revisionsPerPage || out.Next == 0 || looked >= maxSearched {
			break
		}
		o.Before = out.Next
	}
	writeJSON(w, http.StatusOK, out)
}

// filter chooses revisions. Its zero value takes all but the autoscaler's.
type filter struct {
	from, to   time.Time // to is the first moment after; zero without a limit
	who        string    // a part of callerName, in lower case
	result     string    // one of results, or ""
	autoscaler bool
}

var results = []string{"succeeded", "failed", "aborted", "progress", "unknown"}

// historyFilter reads ?from=TIME&to=TIME&who=NAME&result=RESULT&autoscaler=show,
// all of them optional. problem says what is wrong with it.
func historyFilter(q url.Values) (f filter, problem string) {
	for name, to := range map[string]*time.Time{"from": &f.from, "to": &f.to} {
		if v := q.Get(name); v != "" {
			var err error
			if *to, err = time.Parse(time.RFC3339, v); err != nil {
				return f, "The dates are not valid."
			}
		}
	}
	if !f.from.IsZero() && !f.to.IsZero() && !f.from.Before(f.to) {
		return f, "The first date must not be after the last."
	}
	if f.result = q.Get("result"); f.result != "" && !slices.Contains(results, f.result) {
		return f, "The result must be " + strings.Join(results, ", ") + "."
	}
	f.who = strings.ToLower(strings.TrimSpace(q.Get("who")))
	f.autoscaler = q.Get("autoscaler") == "show" || f.who == "autoscaler"
	return f, ""
}

func (f filter) match(v sdk.Revision) bool {
	return (f.autoscaler || v.Caller != autoscaler) &&
		(f.to.IsZero() || v.CreatedAt.Before(f.to)) &&
		(f.from.IsZero() || !v.CreatedAt.Before(f.from)) &&
		strings.Contains(callerName(v.Caller), f.who) &&
		(f.result == "" || f.result == resultOf(v.Phase))
}

const autoscaler = "system:autoscaler"

// callerName is what the page shows for a caller, in lower case: see who in
// web/src/lib/history.ts.
func callerName(caller string) string {
	switch {
	case caller == "":
		return "unknown"
	case caller == autoscaler:
		return "autoscaler"
	case strings.HasPrefix(caller, "system:"), strings.HasPrefix(caller, "kontiner:controller/"):
		return "kontiner"
	}
	if _, name, ok := strings.Cut(caller, "/"); ok {
		caller = name
	}
	return strings.ToLower(caller)
}

func resultOf(phase string) string {
	switch phase {
	case "":
		return "unknown"
	case sdk.PhaseSucceeded, sdk.PhaseFailed, sdk.PhaseAborted:
		return strings.ToLower(phase)
	}
	return "progress"
}

// revisions asks for a page of a Box's history. When it returns false, it has
// answered. The caller has checked that the user may see the Box.
func (s *server) revisions(w http.ResponseWriter, r *http.Request, box string, o sdk.RevisionOptions) (*sdk.RevisionPage, bool) {
	page, err := s.Cluster.ListRevisions(r.Context(), box, o)
	if errors.Is(err, sdk.ErrNotFound) {
		noBox(w) // deleted just now
		return nil, false
	}
	// A master that does not have the call answers 404 without a code.
	var e *sdk.APIError
	if errors.As(err, &e) && e.Status == http.StatusNotFound {
		writeError(w, http.StatusBadGateway, "cluster_too_old", "This version of Kontiner cannot list revisions. Upgrade it to see the history.")
		return nil, false
	}
	if err != nil {
		clusterError(w, r, err)
		return nil, false
	}
	return page, true
}

func revision(v sdk.Revision) Revision {
	x := Revision{Revision: v.Revision, CreatedAt: v.CreatedAt, Current: v.Current, LastSucceeded: v.LastSucceeded,
		Caller: v.Caller, Action: v.Action, RolledBackTo: v.RolledBackTo, Phase: v.Phase, Reason: v.Reason,
		Changes: changesOf(v.Changes)}
	return x
}

// changesOf keeps only the values of shownFields.
func changesOf(changes []sdk.RevisionChange) []Change {
	out := make([]Change, 0, len(changes))
	for _, c := range changes {
		y := Change{Kind: c.Kind, Name: c.Name, Change: c.Change, Fields: make([]Field, 0, len(c.Fields))}
		for _, f := range c.Fields {
			z := Field{Name: f.Name}
			if shownFields[f.Name] {
				z.From, z.To = f.From, f.To
			}
			y.Fields = append(y.Fields, z)
		}
		out = append(out, y)
	}
	return out
}
