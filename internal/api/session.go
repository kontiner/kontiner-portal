package api

import (
	"encoding/json"
	"errors"
	"log"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/auth"
)

const (
	accessCookie  = "portal_access"
	refreshCookie = "portal_refresh"
	refreshPath   = "/api/session" // the only place that needs it
	maxBody       = 64 << 10
)

// guard checks the session, the first password, and the role before a
// handler runs.
func (s *server) guard(r route) http.HandlerFunc {
	return func(w http.ResponseWriter, req *http.Request) {
		limit := int64(maxBody)
		if strings.HasPrefix(req.URL.Path, "/api/manifest") {
			limit = maxManifestBody
		} else if strings.HasPrefix(r.pattern, "POST /api/boxes/{box}/configs/") {
			limit = maxConfigBody
		} else if strings.HasSuffix(r.pattern, "/command") {
			limit = maxCommandBody
		}
		req.Body = http.MaxBytesReader(w, req.Body, limit)
		if r.access == anyone {
			r.handle(w, req, auth.User{})
			return
		}
		u, err := s.Auth.Authenticate(req.Context(), cookie(req, accessCookie))
		if err != nil {
			sessionError(w, req, err)
			return
		}
		if r.access != signedIn {
			if u.MustChangePassword {
				writeError(w, http.StatusForbidden, "password_change_required", "Change your password first.")
				return
			}
			need := map[access]auth.Role{viewers: auth.Viewer, unlimited: auth.Viewer, operators: auth.Operator, admins: auth.Admin}[r.access]
			if !u.Role.AtLeast(need) {
				writeError(w, http.StatusForbidden, "forbidden", "Your role may not do this.")
				return
			}
			if r.access == unlimited && u.Boxes != nil {
				writeError(w, http.StatusForbidden, "forbidden", "Only users who may see every Box can see this.")
				return
			}
		}
		r.handle(w, req, u)
	}
}

func cookie(r *http.Request, name string) string {
	c, err := r.Cookie(name)
	if err != nil {
		return ""
	}
	return c.Value
}

// sessionError answers a failed sign-in or check. Unexpected errors go to
// the log only.
func sessionError(w http.ResponseWriter, r *http.Request, err error) {
	var early auth.ErrTooEarly
	switch {
	case errors.As(err, &early):
		w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(early.Wait.Seconds()))))
		writeError(w, http.StatusTooManyRequests, "too_many_attempts", tooEarly(early))
	case errors.Is(err, auth.ErrSignIn):
		writeError(w, http.StatusUnauthorized, "wrong_password", "Wrong user name or password.")
	case errors.Is(err, auth.ErrNoSession):
		writeError(w, http.StatusUnauthorized, "no_session", "Sign in again.")
	case errors.Is(err, auth.ErrWeakPassword):
		writeError(w, http.StatusBadRequest, "weak_password", err.Error())
	case r.Context().Err() != nil: // the browser went away
	default:
		log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
		writeError(w, http.StatusInternalServerError, "internal", "Something went wrong. The portal's log has the details.")
	}
}

func tooEarly(e auth.ErrTooEarly) string {
	return "Too many failed attempts. Try again in " + strconv.Itoa(int(math.Ceil(e.Wait.Seconds()))) + " s."
}

func setTokens(w http.ResponseWriter, t auth.Tokens) {
	setCookie(w, accessCookie, t.Access, "/", auth.AccessLife)
	if t.Refresh != "" {
		setCookie(w, refreshCookie, t.Refresh, refreshPath, auth.RefreshLife)
	}
}

func setCookie(w http.ResponseWriter, name, value, path string, life time.Duration) {
	c := &http.Cookie{Name: name, Value: value, Path: path, MaxAge: int(life / time.Second), HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode}
	if value == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, c)
}

func (s *server) record(r *http.Request, user, action, result string) {
	s.recordOn(r, user, action, "", result)
}

func (s *server) recordOn(r *http.Request, user, action, target, result string) {
	s.Log.Add(r.Context(), audit.Entry{At: time.Now(), User: user, Action: action, Target: target, Result: result, Source: address(r)})
}

func address(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "invalid", "The request is not valid.") // no details: it can hold a password
		return false
	}
	return true
}

// SignInRequest is the body of POST /api/session.
type SignInRequest struct {
	Name     string `json:"name"`
	Password string `json:"password"`
}

func (s *server) signIn(w http.ResponseWriter, r *http.Request, _ auth.User) {
	var req SignInRequest
	if !decode(w, r, &req) {
		return
	}
	u, t, err := s.Auth.SignIn(r.Context(), req.Name, req.Password, address(r))
	if err != nil {
		if errors.Is(err, auth.ErrSignIn) {
			name := "(unknown user)"
			if s.Auth.Known(r.Context(), req.Name) {
				name = req.Name
			}
			s.record(r, name, "sign in", "refused")
		}
		sessionError(w, r, err)
		return
	}
	s.record(r, u.Name, "sign in", "done")
	setTokens(w, t)
	writeJSON(w, http.StatusOK, u)
}

func (s *server) refresh(w http.ResponseWriter, r *http.Request, _ auth.User) {
	u, t, err := s.Auth.Refresh(r.Context(), cookie(r, refreshCookie))
	if err != nil {
		if errors.Is(err, auth.ErrNoSession) {
			clearTokens(w)
		}
		sessionError(w, r, err)
		return
	}
	setTokens(w, t)
	writeJSON(w, http.StatusOK, u)
}

func (s *server) session(w http.ResponseWriter, _ *http.Request, u auth.User) {
	writeJSON(w, http.StatusOK, u)
}

func (s *server) signOut(w http.ResponseWriter, r *http.Request, u auth.User) {
	if err := s.Auth.SignOut(r.Context(), u); err != nil {
		sessionError(w, r, err)
		return
	}
	s.record(r, u.Name, "sign out", "done")
	clearTokens(w)
	w.WriteHeader(http.StatusNoContent)
}

func clearTokens(w http.ResponseWriter) {
	setCookie(w, accessCookie, "", "/", 0)
	setCookie(w, refreshCookie, "", refreshPath, 0)
}

// PasswordRequest is the body of POST /api/password.
type PasswordRequest struct {
	Current string `json:"current"`
	New     string `json:"new"`
}

func (s *server) changePassword(w http.ResponseWriter, r *http.Request, u auth.User) {
	var req PasswordRequest
	if !decode(w, r, &req) {
		return
	}
	changed, t, err := s.Auth.ChangePassword(r.Context(), u, req.Current, req.New, address(r))
	if errors.Is(err, auth.ErrSignIn) {
		// 403, not 401: the session is fine, so the page must not sign in again.
		s.record(r, u.Name, "change password", "refused")
		writeError(w, http.StatusForbidden, "wrong_password", "The current password is wrong.")
		return
	}
	if err != nil {
		sessionError(w, r, err)
		return
	}
	s.record(r, u.Name, "change password", "done")
	setTokens(w, t)
	writeJSON(w, http.StatusOK, changed)
}
