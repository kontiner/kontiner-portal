package api

import (
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

// maxCompared is how many revisions one comparison may span, read
// comparedPerPage at a time, which is as many as the master sends.
const (
	maxCompared     = 1000
	comparedPerPage = 200
)

// Comparison is the answer of GET /api/boxes/{box}/comparison?from=R&to=R:
// what differs in the later revision, to, from the earlier one. The master only
// says what each revision changed from the one before, without the values of
// most fields, so this adds those steps up.
type Comparison struct {
	From    ComparedRevision `json:"from"`
	To      ComparedRevision `json:"to"`
	Changes []NetChange      `json:"changes"`
}

type ComparedRevision struct {
	Revision  int64     `json:"revision"`
	CreatedAt time.Time `json:"createdAt"`
	Caller    string    `json:"caller"` // as in Revision
}

// NetChange is as Change. Maybe says that it can also be the same again: it
// was removed and added, or an object of a plugin changed more than once.
type NetChange struct {
	Kind   string     `json:"kind"`
	Name   string     `json:"name"`
	Change string     `json:"change"`
	Maybe  bool       `json:"maybe"`
	Fields []NetField `json:"fields"`
}

// NetField is as Field. Maybe says that it changed more than once and that its
// values are not known, so that it can be the same again.
type NetField struct {
	Field
	Maybe bool `json:"maybe"`
}

func (s *server) compare(w http.ResponseWriter, r *http.Request, u auth.User) {
	b := s.box(w, r, u)
	if b == nil {
		return
	}
	from, err := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
	to, err2 := strconv.ParseInt(r.URL.Query().Get("to"), 10, 64)
	switch {
	case err != nil || err2 != nil || from < 1 || to < 1:
		writeError(w, http.StatusBadRequest, "invalid", "Choose two revisions by their numbers.")
		return
	case from >= to:
		writeError(w, http.StatusBadRequest, "invalid", "The first revision must be older than the second.")
		return
	case to > b.Revision:
		noRevision(w, to)
		return
	case to-from > maxCompared:
		writeError(w, http.StatusBadRequest, "invalid", "The two revisions can be at most "+strconv.Itoa(maxCompared)+" apart.")
		return
	}
	var steps []Revision // newest first, from included
	for before := to + 1; before > 0; {
		page, ok := s.revisions(w, r, b.Name, sdk.RevisionOptions{Before: before, Limit: comparedPerPage})
		if !ok {
			return
		}
		for _, v := range page.Items {
			if v.Revision >= from {
				steps = append(steps, revision(v))
			}
		}
		if n := len(page.Items); n == 0 || page.Items[n-1].Revision <= from || page.Next >= before {
			break
		}
		before = page.Next
	}
	if len(steps) == 0 || steps[0].Revision != to {
		noRevision(w, to)
		return
	}
	first := steps[len(steps)-1]
	if first.Revision != from {
		noRevision(w, from)
		return
	}
	slices.Reverse(steps)
	last := steps[len(steps)-1]
	writeJSON(w, http.StatusOK, Comparison{Changes: netChanges(steps[1:]),
		From: ComparedRevision{first.Revision, first.CreatedAt, first.Caller},
		To:   ComparedRevision{last.Revision, last.CreatedAt, last.Caller}})
}

func noRevision(w http.ResponseWriter, n int64) {
	writeError(w, http.StatusNotFound, "no_revision", "This Box has no revision "+strconv.FormatInt(n, 10)+".")
}

// member is what is known of one member of the Box after some steps.
type member struct {
	kind, name  string
	before, now bool // whether it exists
	remade      bool // removed and added again: nothing is known of its fields
	unnamed     int  // changes that do not say in which field
	fields      []*netField
}

type netField struct {
	Field
	times int
}

// netChanges adds up what revisions changed, oldest first.
func netChanges(steps []Revision) []NetChange {
	var members []*member
	for _, step := range steps {
		for _, c := range step.Changes {
			i := slices.IndexFunc(members, func(m *member) bool { return m.kind == c.Kind && m.name == c.Name })
			if i < 0 {
				i = len(members)
				members = append(members, &member{kind: c.Kind, name: c.Name, before: c.Change != sdk.ChangeAdded})
			} else if c.Change == sdk.ChangeAdded {
				members[i].remade = true
			}
			members[i].add(c)
		}
	}
	out := []NetChange{}
	for _, m := range members {
		if c, ok := m.net(); ok {
			out = append(out, c)
		}
	}
	return out
}

func (m *member) add(c Change) {
	m.now = c.Change != sdk.ChangeRemoved
	if c.Change != sdk.ChangeChanged {
		return
	}
	if len(c.Fields) == 0 {
		m.unnamed++
	}
	for _, f := range c.Fields {
		i := slices.IndexFunc(m.fields, func(n *netField) bool { return n.Name == f.Name })
		if i < 0 {
			i = len(m.fields)
			m.fields = append(m.fields, &netField{Field: f})
		}
		m.fields[i].To = f.To
		m.fields[i].times++
	}
}

// net is false when nothing differs in the end.
func (m *member) net() (NetChange, bool) {
	c := NetChange{Kind: m.kind, Name: m.name, Change: sdk.ChangeChanged, Fields: []NetField{}}
	switch {
	case !m.before && !m.now:
		return c, false
	case !m.before:
		c.Change = sdk.ChangeAdded
		return c, true
	case !m.now:
		c.Change = sdk.ChangeRemoved
		return c, true
	case m.remade:
		c.Maybe = true
		return c, true
	}
	for _, f := range m.fields {
		if shownFields[f.Name] {
			if f.From != f.To {
				c.Fields = append(c.Fields, NetField{Field: f.Field})
			}
			continue
		}
		c.Fields = append(c.Fields, NetField{Field: f.Field, Maybe: f.times > 1})
	}
	c.Maybe = m.unnamed > 1 && len(c.Fields) == 0
	return c, m.unnamed > 0 || len(c.Fields) > 0
}
