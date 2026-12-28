package api

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

const (
	firstLogLines = 200
	moreLogLines  = 1000 // the most that Kontiner gives at once
	// logOverlap is how much more than the time since the last answer is
	// asked for. It covers how long an answer takes.
	logOverlap = 15 * time.Second
	maxSince   = 720 * time.Hour // the most that Kontiner takes
)

// LogPage is the answer of GET /api/boxes/{box}/instances/{instance}/logs
// [?cursor=CURSOR]. Without a cursor it has the newest lines, and with the
// cursor of an earlier answer the lines after those.
type LogPage struct {
	Lines  []LogLine `json:"lines"` // oldest first
	Cursor string    `json:"cursor"`
	Gap    bool      `json:"gap"` // lines before these were left out
}

// LogLine is one line of an instance's log.
type LogLine struct {
	Time   time.Time `json:"time,omitzero"`
	Stream string    `json:"stream"` // stdout, stderr, or event
	Text   string    `json:"text"`
}

func (s *server) logs(w http.ResponseWriter, r *http.Request, u auth.User) {
	_, in := s.instance(w, r, u)
	if in == nil {
		return
	}
	id := in.ID
	var c logCursor
	o := sdk.LogOptions{Instance: id, Limit: firstLogLines}
	now := time.Now()
	if v := r.URL.Query().Get("cursor"); v != "" {
		var err error
		if c, err = parseLogCursor(v); err != nil {
			writeError(w, http.StatusBadRequest, "invalid", "The cursor is not from an earlier answer.")
			return
		}
		o.Limit, o.Since = moreLogLines, min(max(now.Sub(c.asked), 0)+logOverlap, maxSince)
	}
	l, err := s.Cluster.Logs(r.Context(), o)
	if errors.Is(err, sdk.ErrNotFound) {
		noInstance(w)
		return
	}
	if err != nil {
		clusterError(w, r, err)
		return
	}
	if len(l.Errors) > 0 {
		log.Printf("portal: logs of %s: %s", id, l.Errors[0].Message)
		writeError(w, http.StatusBadGateway, "logs_unavailable", "The logs of this instance cannot be read now. Its node may be down.")
		return
	}
	writeJSON(w, http.StatusOK, c.next(l, o.Limit, now))
}

// instance returns the instance that the path names and its Box, or answers the
// request and returns nil. The master and Prometheus would tell the portal about
// any instance, so each route that names one starts here.
func (s *server) instance(w http.ResponseWriter, r *http.Request, u auth.User) (*sdk.Box, *sdk.Instance) {
	b := s.box(w, r, u)
	if b == nil {
		return nil, nil
	}
	i := slices.IndexFunc(b.Instances, func(in sdk.Instance) bool { return in.ID == r.PathValue("instance") })
	if i < 0 {
		noInstance(w)
		return nil, nil
	}
	return b, &b.Instances[i]
}

func noInstance(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "not_found", "This Box has no such instance. It may have been replaced.")
}

// logCursor says which lines a page already has. Kontiner can only be asked
// for the lines of the last so many seconds, so answers overlap.
type logCursor struct {
	// asked is when the last answer was asked for, by the portal's clock: a
	// worker's clock can differ from it.
	asked time.Time
	// last is the newest line's time, and same how many lines have it: more
	// lines with that time can follow, even with the same text.
	last time.Time
	same int
}

func (c logCursor) String() string {
	return fmt.Sprintf("%d.%d.%d", c.asked.UnixMilli(), c.last.UnixNano(), c.same)
}

func parseLogCursor(s string) (logCursor, error) {
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return logCursor{}, errors.New("not three numbers")
	}
	var n [3]int64
	for i, p := range parts {
		var err error
		if n[i], err = strconv.ParseInt(p, 10, 64); err != nil {
			return logCursor{}, err
		}
	}
	if n[0] < 0 || n[2] < 0 {
		return logCursor{}, errors.New("negative")
	}
	return logCursor{time.UnixMilli(n[0]), time.Unix(0, n[1]), int(n[2])}, nil
}

// next returns the lines of l that come after c. l was asked for at now with
// at most limit lines.
func (c logCursor) next(l *sdk.Logs, limit int, now time.Time) LogPage {
	first := c.asked.IsZero()
	p := LogPage{Lines: []LogLine{}}
	if !first && (len(l.Lines) >= limit || l.Truncated) {
		// Older lines were cut off. Unless one that was shown is still here,
		// some were never shown.
		p.Gap = !slices.ContainsFunc(l.Lines, func(x sdk.LogLine) bool { return !x.Time.IsZero() && x.Time.Before(c.last) })
	}
	n := logCursor{now, c.last, c.same}
	if first {
		n.last = time.Unix(0, 0)
	}
	skip := c.same
	for _, x := range l.Lines {
		if !first {
			if x.Time.Before(c.last) {
				continue
			}
			if x.Time.Equal(c.last) && skip > 0 {
				skip--
				continue
			}
		}
		switch {
		case x.Time.After(n.last):
			n.last, n.same = x.Time, 1
		case x.Time.Equal(n.last):
			n.same++
		}
		p.Lines = append(p.Lines, LogLine{Time: x.Time, Stream: x.Stream, Text: x.Text})
	}
	p.Cursor = n.String()
	return p
}
