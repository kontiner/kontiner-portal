package api

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

const revisionsPerPage = 50

// History is the answer of GET /api/boxes/{box}/revisions[?before=REVISION],
// newest first.
type History struct {
	Items []Revision `json:"items"`
	// Next is the before of the following page, 0 on the last one.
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
	o := sdk.RevisionOptions{Limit: revisionsPerPage}
	if v := r.URL.Query().Get("before"); v != "" {
		var err error
		if o.Before, err = strconv.ParseInt(v, 10, 64); err != nil || o.Before < 1 {
			writeError(w, http.StatusBadRequest, "invalid", "The revision to start from must be a positive number.")
			return
		}
	}
	page, ok := s.revisions(w, r, b.Name, o)
	if !ok {
		return
	}
	out := History{Items: make([]Revision, 0, len(page.Items)), Next: page.Next}
	for _, v := range page.Items {
		out.Items = append(out.Items, revision(v))
	}
	writeJSON(w, http.StatusOK, out)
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
		Changes: make([]Change, 0, len(v.Changes))}
	for _, c := range v.Changes {
		y := Change{Kind: c.Kind, Name: c.Name, Change: c.Change, Fields: make([]Field, 0, len(c.Fields))}
		for _, f := range c.Fields {
			z := Field{Name: f.Name}
			if shownFields[f.Name] {
				z.From, z.To = f.From, f.To
			}
			y.Fields = append(y.Fields, z)
		}
		x.Changes = append(x.Changes, y)
	}
	return x
}
