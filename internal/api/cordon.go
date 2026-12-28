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

// UncordonRequest is the body of POST /api/nodes/{node}/uncordon.
type UncordonRequest struct {
	// EndDrain: the user knows that the node is draining, which uncordon ends.
	EndDrain bool `json:"endDrain"`
}

// cordon keeps new instances off a node.
func (s *server) cordon(w http.ResponseWriter, r *http.Request, u auth.User) {
	s.changeNode(w, r, u, "cordon node", func(n sdk.Node) (string, *refusal) {
		if n.Cordoned {
			return "it was cordoned already", nil
		}
		return "", nil
	}, s.Cluster.CordonNode)
}

// uncordon lets new instances on a node again.
func (s *server) uncordon(w http.ResponseWriter, r *http.Request, u auth.User) {
	var req UncordonRequest
	if !decode(w, r, &req) {
		return
	}
	s.changeNode(w, r, u, "uncordon node", func(n sdk.Node) (string, *refusal) {
		switch {
		case n.Draining && !req.EndDrain:
			return "", &refusal{http.StatusConflict, "node_draining", "This node is draining, and uncordon would end that. Check it again.", "it was draining"}
		case n.Draining:
			return "this also ended its drain", nil
		case !n.Cordoned:
			return "it was not cordoned", nil
		}
		return "", nil
	}, s.Cluster.UncordonNode)
}

// changeNode changes a node with do and records it. look says from the node
// as it is what the log should add, or why the change is not made. The master
// takes the same change again, so a repeated one is no error.
func (s *server) changeNode(w http.ResponseWriter, r *http.Request, u auth.User, action string, look func(sdk.Node) (string, *refusal), do func(context.Context, string) (*sdk.Node, error)) {
	nodes, err := s.Cluster.ListNodes(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	i := slices.IndexFunc(nodes, func(n sdk.Node) bool { return n.Name == r.PathValue("node") })
	if i < 0 {
		writeError(w, http.StatusNotFound, "no_node", "There is no such node.")
		return
	}
	n := nodes[i]
	record := func(result string) {
		s.Log.Add(r.Context(), audit.Entry{At: time.Now(), User: u.Name, Action: action, Target: n.Name, Result: result, Source: address(r)})
	}
	more, no := look(n)
	if no == nil {
		// Also when the browser goes away: the master may have the request already.
		_, err = do(context.WithoutCancel(r.Context()), n.Name)
	}
	if errors.Is(err, sdk.ErrNotFound) {
		no = &refusal{http.StatusNotFound, "no_node", "There is no such node.", "no such node"}
	}
	var down *sdk.TransportError
	switch {
	case no != nil:
		record("refused: " + no.why)
		writeError(w, no.status, no.code, no.message)
	case err == nil:
		if more != "" {
			more = ": " + more
		}
		record("succeeded" + more)
		w.WriteHeader(http.StatusNoContent)
	case errors.As(err, &down):
		log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
		record("unknown: the master did not answer")
		writeError(w, http.StatusBadGateway, "result_unknown", "The master did not answer. The change may have been made: check the node.")
	default:
		record("failed: the master answered with an error")
		clusterError(w, r, err)
	}
}
