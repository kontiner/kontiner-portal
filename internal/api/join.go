package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

// joinFor is how long a worker can join with a token from here.
const joinFor = 15 * time.Minute

// JoinToken is the answer of POST /api/nodes/join-token: what one new worker
// needs to join the cluster. Only this answer has the token.
type JoinToken struct {
	Token string `json:"token"`
	// ValidSeconds counts from now, so the browser's clock may be wrong.
	ValidSeconds int64  `json:"validSeconds"`
	CASHA256     string `json:"caSha256"`
	Version      string `json:"version"` // of the master
	Server       string `json:"server"`  // the master, as the portal reaches it
}

// joinToken issues a token with which one worker can join. The activity log
// records that, without the token.
func (s *server) joinToken(w http.ResponseWriter, r *http.Request, u auth.User) {
	const action, target = "create join token", "for one node"
	// Also when the browser goes away: the master may have the request already.
	t, err := s.Cluster.CreateJoinToken(context.WithoutCancel(r.Context()), joinFor)
	var down *sdk.TransportError
	switch {
	case err == nil:
		s.recordOn(r, u.Name, action, target, "succeeded: valid for "+joinFor.String())
		writeJSON(w, http.StatusCreated, JoinToken{Token: t.Token, ValidSeconds: int64(joinFor.Seconds()), CASHA256: t.CASHA256, Version: t.Version, Server: s.Server})
	case errors.Is(err, sdk.ErrIncompatible):
		log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
		s.recordOn(r, u.Name, action, target, "failed: this version of Kontiner cannot do it")
		writeError(w, http.StatusBadGateway, "cluster_too_old", "This version of Kontiner cannot issue a token for the portal. Upgrade it first.")
	case errors.As(err, &down):
		s.recordOn(r, u.Name, action, target, "unknown: the master did not answer")
		clusterError(w, r, err)
	default:
		s.recordOn(r, u.Name, action, target, "failed: the master answered with an error")
		clusterError(w, r, err)
	}
}
