package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

// UserList is the answer of GET /api/users.
type UserList struct {
	Items []auth.Account `json:"items"`
}

// AccessRequest is the part of a request that sets what a user may use. Both
// fields must be there: a forgotten list must not mean every Box.
type AccessRequest struct {
	Role  auth.Role       `json:"role"`
	Boxes json.RawMessage `json:"boxes"` // a list, or null for every Box
}

func (a AccessRequest) access() (auth.Access, bool) {
	out := auth.Access{Role: a.Role}
	if a.Boxes == nil || json.Unmarshal(a.Boxes, &out.Boxes) != nil {
		return auth.Access{}, false
	}
	return out, true
}

// NewUserRequest is the body of POST /api/users.
type NewUserRequest struct {
	Name string `json:"name"`
	AccessRequest
}

// ChangeUserRequest is the body of PUT /api/users/{name}.
type ChangeUserRequest struct {
	AccessRequest
	Disabled *bool `json:"disabled"`
}

// PasswordResponse carries a new password, which is shown once.
type PasswordResponse struct {
	Password string `json:"password"`
}

func (s *server) listUsers(w http.ResponseWriter, r *http.Request, _ auth.User) {
	users, err := s.Auth.Users(r.Context())
	if err != nil {
		usersError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, UserList{users})
}

func (s *server) addUser(w http.ResponseWriter, r *http.Request, u auth.User) {
	var req NewUserRequest
	if !decode(w, r, &req) {
		return
	}
	access, ok := req.access()
	if !ok {
		writeError(w, http.StatusBadRequest, "invalid", "Give boxes: a list of names, or null for every Box.")
		return
	}
	password, err := s.Auth.AddUser(r.Context(), req.Name, access)
	if err != nil {
		usersError(w, r, err)
		return
	}
	s.recordOn(r, u.Name, "add user", req.Name, "done: "+describe(access, false))
	writeJSON(w, http.StatusCreated, PasswordResponse{password})
}

func (s *server) changeUser(w http.ResponseWriter, r *http.Request, u auth.User) {
	var req ChangeUserRequest
	if !decode(w, r, &req) {
		return
	}
	access, ok := req.access()
	if !ok || req.Disabled == nil {
		writeError(w, http.StatusBadRequest, "invalid", "Give disabled, and boxes: a list of names, or null for every Box.")
		return
	}
	name := r.PathValue("name")
	before, err := s.Auth.Account(r.Context(), name)
	if err == nil {
		err = s.Auth.ChangeUser(r.Context(), name, access, *req.Disabled)
	}
	if err != nil {
		s.refused(r, u, "change user", name, err)
		usersError(w, r, err)
		return
	}
	s.recordOn(r, u.Name, "change user", name, "done: "+describe(auth.Access{Role: before.Role, Boxes: before.Boxes}, before.Disabled)+" -> "+describe(access, *req.Disabled))
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) deleteUser(w http.ResponseWriter, r *http.Request, u auth.User) {
	name := r.PathValue("name")
	if err := s.Auth.DeleteUser(r.Context(), name); err != nil {
		s.refused(r, u, "delete user", name, err)
		usersError(w, r, err)
		return
	}
	s.recordOn(r, u.Name, "delete user", name, "done")
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) resetPassword(w http.ResponseWriter, r *http.Request, u auth.User) {
	name := r.PathValue("name")
	password, err := s.Auth.ResetPassword(r.Context(), name)
	if err != nil {
		usersError(w, r, err)
		return
	}
	s.recordOn(r, u.Name, "reset password", name, "done")
	writeJSON(w, http.StatusOK, PasswordResponse{password})
}

// refused records an attempt on the last admin. Other errors changed nothing
// and say nothing about anyone.
func (s *server) refused(r *http.Request, u auth.User, action, name string, err error) {
	if errors.Is(err, auth.ErrLastAdmin) {
		s.recordOn(r, u.Name, action, name, "refused: last active admin")
	}
}

// describe says for the activity log what a user may use.
func describe(a auth.Access, disabled bool) string {
	boxes := "every Box"
	if a.Boxes != nil {
		if boxes = "no Box"; len(a.Boxes) > 0 {
			boxes = "Boxes " + strings.Join(a.Boxes, ", ")
		}
	}
	s := string(a.Role) + ", " + boxes
	if disabled {
		s += ", disabled"
	}
	return s
}

func usersError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, auth.ErrInvalid):
		writeError(w, http.StatusBadRequest, "invalid", err.Error())
	case errors.Is(err, auth.ErrExists):
		writeError(w, http.StatusConflict, "exists", "A user with this name exists.")
	case errors.Is(err, auth.ErrNoUser):
		writeError(w, http.StatusNotFound, "not_found", "There is no such user.")
	case errors.Is(err, auth.ErrLastAdmin):
		writeError(w, http.StatusConflict, "last_admin", "This is the last active admin. Make someone else an admin first.")
	default:
		sessionError(w, r, err)
	}
}
