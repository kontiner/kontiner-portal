// Package api is the portal's HTTP interface: JSON under /api, and the web
// app for every other path.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"path"
	"strings"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/auth"
)

// Cluster is what the portal needs from the Kontiner master. *sdk.Client
// implements it.
type Cluster interface {
	ListBoxes(ctx context.Context) ([]sdk.BoxSummary, error)
}

// Config is what the handler needs.
type Config struct {
	Cluster Cluster
	App     fs.FS // the built web app
	Auth    *auth.Service
	Log     audit.Log
}

type server struct{ Config }

// access is who may call a route.
type access int

const (
	anyone    access = iota // no session needed
	signedIn                // also before the first password is changed
	viewers                 // every role
	operators               // operator and admin
	admins
)

type route struct {
	pattern string
	access  access
	handle  func(http.ResponseWriter, *http.Request, auth.User)
}

// routes is every route of the API. A handler that names or lists a Box also
// checks User.MayUseBox.
func (s *server) routes() []route {
	return []route{
		{"POST /api/session", anyone, s.signIn},
		{"POST /api/session/refresh", anyone, s.refresh},
		{"GET /api/session", signedIn, s.session},
		{"DELETE /api/session", signedIn, s.signOut},
		{"POST /api/password", signedIn, s.changePassword},
		{"GET /api/boxes", viewers, s.listBoxes},
		{"GET /api/users", admins, s.listUsers},
		{"POST /api/users", admins, s.addUser},
		{"PUT /api/users/{name}", admins, s.changeUser},
		{"DELETE /api/users/{name}", admins, s.deleteUser},
		{"POST /api/users/{name}/password", admins, s.resetPassword},
		{"GET /api/activity", admins, s.activity},
	}
}

// New returns the portal's handler.
func New(cfg Config) http.Handler {
	s := &server{cfg}
	mux := http.NewServeMux()
	for _, r := range s.routes() {
		mux.HandleFunc(r.pattern, s.guard(r))
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such API route")
	})
	mux.Handle("/", webApp(cfg.App))
	return protect(mux)
}

// protect adds the headers every response needs, and refuses a request whose
// Host is not this computer, so that a website cannot point its own name at
// 127.0.0.1 and call the portal through the user's browser.
func protect(next http.Handler) http.Handler {
	// Refuses changes sent by another website's page. The cookies are also
	// SameSite=Strict.
	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusForbidden, "forbidden", "the request comes from another website")
	}))
	next = csrf.Handler(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "frame-ancestors 'none'")
		if !localHost(r.Host) {
			writeError(w, http.StatusForbidden, "forbidden", "open the portal at localhost or 127.0.0.1")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func localHost(hostport string) bool {
	host, _, err := net.SplitHostPort(hostport)
	if err != nil {
		host = strings.Trim(hostport, "[]")
	}
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Box is one row of the Boxes page.
type Box struct {
	Name                  string    `json:"name"`
	Revision              int64     `json:"revision"`
	LastSucceededRevision int64     `json:"lastSucceededRevision"` // 0: none yet
	LastOperationPhase    string    `json:"lastOperationPhase"`    // "" when unknown
	Instances             int       `json:"instances"`
	Ready                 int       `json:"ready"`
	UpdatedAt             time.Time `json:"updatedAt"`
}

// BoxList is the answer of GET /api/boxes.
type BoxList struct {
	Items []Box `json:"items"`
}

func (s *server) listBoxes(w http.ResponseWriter, r *http.Request, u auth.User) {
	boxes, err := s.Cluster.ListBoxes(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	out := BoxList{Items: make([]Box, 0, len(boxes))}
	for _, b := range boxes {
		if !u.MayUseBox(b.Name) {
			continue
		}
		out.Items = append(out.Items, Box{Name: b.Name, Revision: b.Revision, LastSucceededRevision: b.LastSucceededRevision,
			LastOperationPhase: b.LastOperationPhase, Instances: b.Instances, Ready: b.Ready, UpdatedAt: b.UpdatedAt})
	}
	writeJSON(w, http.StatusOK, out)
}

// clusterError answers a failed call to the master. Its details can name
// internal addresses, so they go to the log and not to the browser.
func clusterError(w http.ResponseWriter, r *http.Request, err error) {
	if r.Context().Err() != nil {
		return // the browser went away
	}
	log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
	var down *sdk.TransportError
	switch {
	case errors.As(err, &down):
		writeError(w, http.StatusBadGateway, "cluster_unreachable", "The portal cannot connect to the Kontiner master.")
	case errors.Is(err, sdk.ErrUnauthenticated), errors.Is(err, sdk.ErrForbidden):
		writeError(w, http.StatusBadGateway, "cluster_refused", "The Kontiner master refused the portal's certificate.")
	default:
		writeError(w, http.StatusBadGateway, "cluster_error", "The Kontiner master answered with an error. The portal's log has the details.")
	}
}

// ErrorBody is every error answer of the API.
type ErrorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	var b ErrorBody
	b.Error.Code, b.Error.Message = code, message
	writeJSON(w, status, b)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// fallback is the page SvelteKit builds for every route of the app.
const fallback = "200.html"

// webApp serves the built files, and the fallback page for the app's routes.
func webApp(app fs.FS) http.Handler {
	files := http.FileServerFS(app)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if st, err := fs.Stat(app, name); err == nil && !st.IsDir() && name != fallback {
			if strings.HasPrefix(name, "_app/immutable/") { // the name has a hash of the content
				w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			} else {
				w.Header().Set("Cache-Control", "no-cache")
			}
			files.ServeHTTP(w, r)
			return
		}
		if strings.HasPrefix(name, "_app/") { // a file of another version, not a page
			http.NotFound(w, r)
			return
		}
		page, err := fs.ReadFile(app, fallback)
		if err != nil {
			http.Error(w, "The web app is not built: run make build.", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(page)
	})
}
