package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

// DeleteBoxRequest is the body of POST /api/boxes/{box}/delete.
type DeleteBoxRequest struct {
	Name     string `json:"name"`     // of the Box, as the user typed it
	Password string `json:"password"` // the user's own, again
	Revision int64  `json:"revision"` // as in ScaleRequest
}

// deleteBox stops and removes a Box. Kontiner keeps its volumes.
func (s *server) deleteBox(w http.ResponseWriter, r *http.Request, u auth.User) {
	b := s.box(w, r, u)
	if b == nil {
		return
	}
	var req DeleteBoxRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Revision < 1 {
		writeError(w, http.StatusBadRequest, "invalid", "Give the Box's revision.")
		return
	}
	s.change(w, r, u, b, req.Revision, "delete box", b.Name, fmt.Sprintf("revision %d", req.Revision), func(ctx context.Context) (*sdk.Result, error) {
		if b.Name == portalBox { // it could not even say how that ended
			return nil, &refusal{http.StatusForbidden, "own_box", "The portal cannot delete itself. Use kt delete box portal.", "the portal's own Box"}
		}
		if req.Name != b.Name {
			return nil, &refusal{http.StatusBadRequest, "wrong_name", "This is not the name of the Box.", "the typed name is another"}
		}
		if no := s.wrongPassword(r, u, req.Password); no != nil {
			return nil, no
		}
		res, err := s.Cluster.DeleteBox(ctx, b.Name, sdk.ActionOptions{IfRevision: req.Revision})
		if errors.Is(err, sdk.ErrNotFound) {
			return nil, &refusal{http.StatusNotFound, "no_box", "This Box no longer exists.", "no such Box"}
		}
		return res, err
	})
}

// DeleteCheck is the answer of GET /api/boxes/{box}/delete.
type DeleteCheck struct {
	// Supported: the master can delete a Box only if it is still as the user
	// saw it. The portal deletes none otherwise.
	Supported bool `json:"supported"`
}

func (s *server) deleteCheck(w http.ResponseWriter, r *http.Request, u auth.User) {
	b := s.box(w, r, u)
	if b == nil {
		return
	}
	// No Box has this revision, so a master that knows the condition finds it
	// invalid. An older one has no such call.
	_, err := s.Cluster.DeleteBox(r.Context(), b.Name, sdk.ActionOptions{IfRevision: -1})
	switch {
	case errors.Is(err, sdk.ErrInvalid):
		writeJSON(w, http.StatusOK, DeleteCheck{true})
	case errors.Is(err, sdk.ErrIncompatible):
		writeJSON(w, http.StatusOK, DeleteCheck{false})
	default:
		if err == nil {
			err = errors.New("the master accepted revision -1")
		}
		clusterError(w, r, err)
	}
}

// wrongPassword checks the user's password again.
func (s *server) wrongPassword(r *http.Request, u auth.User, password string) *refusal {
	err := s.Auth.CheckPassword(r.Context(), u, password, address(r))
	var early auth.ErrTooEarly
	switch {
	case err == nil:
		return nil
	case errors.Is(err, auth.ErrSignIn):
		// 403, as in changePassword.
		return &refusal{http.StatusForbidden, "wrong_password", "The password is wrong.", "wrong password"}
	case errors.As(err, &early):
		return &refusal{http.StatusTooManyRequests, "too_many_attempts", tooEarly(early), "too many wrong passwords"}
	}
	log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
	return &refusal{http.StatusInternalServerError, "internal", "Something went wrong. The portal's log has the details.", "the password could not be checked"}
}
