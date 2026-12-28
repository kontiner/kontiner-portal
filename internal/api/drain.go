package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"slices"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/auth"
)

// DrainRequest is the body of POST /api/nodes/{node}/drain.
type DrainRequest struct {
	Version  string `json:"version"`  // of the preview that the user saw
	Password string `json:"password"` // the user's own, again
}

// Drained is its answer: what moves the instances away, one per Box.
type Drained struct {
	Operations []DrainOperation `json:"operations"`
}

// DrainOperation is followed like any other of the Box.
type DrainOperation struct {
	Box       string `json:"box"` // "" when not known
	Operation string `json:"operation"`
}

const drainTooOld = "This version of Kontiner cannot preview a drain, so the portal does not start one. Upgrade it first."

func noNode(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "no_node", "There is no such node.")
}

// previewDrain says what a drain would do now. It changes nothing.
func (s *server) previewDrain(w http.ResponseWriter, r *http.Request, _ auth.User) {
	p, err := s.Cluster.PreviewDrain(r.Context(), r.PathValue("node"))
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, p)
	case errors.Is(err, sdk.ErrNotFound):
		noNode(w)
	case errors.Is(err, sdk.ErrIncompatible):
		writeError(w, http.StatusBadGateway, "cluster_too_old", drainTooOld)
	default:
		clusterError(w, r, err)
	}
}

// DrainStatus is the answer of GET /api/nodes/{node}/drain.
type DrainStatus struct {
	Draining  bool                 `json:"draining"`
	Done      bool                 `json:"done"` // only blocked instances are left
	Remaining []sdk.DrainRemaining `json:"remaining"`
	// Stopped are the Boxes with an instance left that nothing moves any more:
	// their last operation has ended.
	Stopped []string `json:"stopped"`
}

// drainStatus says what is left on a node.
func (s *server) drainStatus(w http.ResponseWriter, r *http.Request, _ auth.User) {
	st, err := s.Cluster.GetDrain(r.Context(), r.PathValue("node"))
	switch {
	case err == nil:
		out := DrainStatus{Draining: st.Draining, Done: st.Done, Remaining: st.Remaining, Stopped: []string{}}
		for _, left := range st.Remaining {
			if left.Blocked != "" || slices.Contains(out.Stopped, left.Box) {
				continue
			}
			if b, err := s.Cluster.GetBox(r.Context(), left.Box); err == nil && sdk.Terminal(b.LastOperationPhase) {
				out.Stopped = append(out.Stopped, left.Box)
			}
		}
		writeJSON(w, http.StatusOK, out)
	case errors.Is(err, sdk.ErrNotFound):
		noNode(w)
	default:
		clusterError(w, r, err)
	}
}

// drain moves the instances of a node away, if that still does what the user
// saw. The log gets the start, and then the result for each Box.
func (s *server) drain(w http.ResponseWriter, r *http.Request, u auth.User) {
	var req DrainRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Version == "" || len(req.Version) > 128 {
		writeError(w, http.StatusBadRequest, "invalid", "Give the version of the preview.")
		return
	}
	// Also when the browser goes away: the master may have the request already.
	ctx, node := context.WithoutCancel(r.Context()), r.PathValue("node")
	// A name that is no node's does not go into the log.
	if _, err := s.Cluster.GetDrain(ctx, node); errors.Is(err, sdk.ErrNotFound) {
		noNode(w)
		return
	} else if err != nil {
		clusterError(w, r, err)
		return
	}
	entry := audit.Entry{User: u.Name, Action: "drain node", Target: node, Source: address(r)}
	record := func(result string) {
		e := entry
		e.At, e.Result = time.Now(), result
		s.Log.Add(ctx, e)
	}
	refuse := func(no *refusal) {
		record("refused: " + no.why)
		writeError(w, no.status, no.code, no.message)
	}
	if no := s.wrongPassword(r, u, req.Password); no != nil {
		refuse(no)
		return
	}
	st, err := s.Cluster.DrainNode(ctx, node, sdk.DrainOptions{IfVersion: req.Version})
	var down *sdk.TransportError
	switch {
	case err == nil:
		s.drainStarted(ctx, w, entry, st)
	case errors.Is(err, sdk.ErrNotFound):
		refuse(&refusal{http.StatusNotFound, "no_node", "There is no such node.", "no such node"})
	case errors.Is(err, sdk.ErrIncompatible):
		refuse(&refusal{http.StatusBadGateway, "cluster_too_old", drainTooOld, "Kontiner is too old"})
	case errors.Is(err, sdk.ErrPrecondition): // it is also an ErrConflict
		refuse(&refusal{http.StatusConflict, "drain_changed", "A drain would now do something else than this showed, so it was not started. Check it again.", "the preview was out of date"})
	case errors.Is(err, sdk.ErrConflict):
		refuse(&refusal{http.StatusConflict, "boxes_busy", "A Box on this node is changing, so the drain was not started. Try again when that has ended.", "a Box was changing"})
	case errors.As(err, &down):
		log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
		record("unknown: the master did not answer")
		writeError(w, http.StatusBadGateway, "result_unknown", "The master did not answer. The drain may have started: check the node.")
	default:
		// The master marks the node first, so an error may come halfway.
		if now, gerr := s.Cluster.GetDrain(ctx, node); gerr != nil || now.Draining {
			log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
			record("unknown: the master answered with an error, and may have started for some Boxes")
			writeError(w, http.StatusBadGateway, "drain_partial", "The master answered with an error. The drain may have started for some Boxes only: check what is left on the node.")
			return
		}
		record("failed: the master answered with an error")
		clusterError(w, r, err)
	}
}

func (s *server) drainStarted(ctx context.Context, w http.ResponseWriter, entry audit.Entry, st *sdk.DrainStatus) {
	entry.At = time.Now()
	out := Drained{Operations: []DrainOperation{}}
	if len(st.Operations) == 0 {
		entry.Result = "succeeded: no instance had to move"
		s.Log.Add(ctx, entry)
	}
	for _, id := range st.Operations {
		op := DrainOperation{Operation: id}
		change := "a Box"
		if res, err := s.Cluster.OperationResult(ctx, id); err == nil && res.Box != "" {
			op.Box, change = res.Box, "Box "+res.Box
		}
		s.Log.Start(ctx, entry, id, change)
		out.Operations = append(out.Operations, op)
	}
	writeJSON(w, http.StatusAccepted, out)
}
