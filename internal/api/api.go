// Package api is the portal's HTTP interface: JSON under /api, and the web
// app for every other path.
package api

import (
	"context"
	"crypto/rand"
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

	"github.com/savana-id/kontiner-portal/internal/alerts"
	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/auth"
	"github.com/savana-id/kontiner-portal/internal/prometheus"
)

// Cluster is what the portal needs from the Kontiner master. *sdk.Client
// implements it.
type Cluster interface {
	ListBoxes(ctx context.Context) ([]sdk.BoxSummary, error)
	GetBox(ctx context.Context, name string) (*sdk.Box, error)
	Logs(ctx context.Context, o sdk.LogOptions) (*sdk.Logs, error)
	ListRevisions(ctx context.Context, box string, o sdk.RevisionOptions) (*sdk.RevisionPage, error)
	ListWorkloads(ctx context.Context) ([]sdk.WorkloadSummary, error)
	ListInstances(ctx context.Context) ([]sdk.Instance, error)
	ListCronJobs(ctx context.Context) ([]sdk.CronJob, error)
	ListAutoscalers(ctx context.Context) ([]sdk.Autoscaler, error)
	ListServices(ctx context.Context) ([]sdk.Service, error)
	ListIngresses(ctx context.Context) ([]sdk.Ingress, error)
	ListVolumes(ctx context.Context) ([]sdk.Volume, error)
	CreateVolume(ctx context.Context, name, node string) (*sdk.VolumeRequest, error)
	ListSecrets(ctx context.Context, box string) ([]sdk.SecretMetadata, error)
	ListConfigs(ctx context.Context) ([]sdk.ConfigSummary, error)
	GetConfig(ctx context.Context, box, name string) (*sdk.BoxConfig, error)
	SetConfigAt(ctx context.Context, box, name, version string, data map[string]string) (*sdk.ConfigChange, error)
	DeleteConfigAt(ctx context.Context, box, name, version string) error
	ListNodes(ctx context.Context) ([]sdk.Node, error)
	Apply(ctx context.Context, manifest []byte, o sdk.ApplyOptions) (*sdk.Result, error)
	GetManifest(ctx context.Context, box string) (*sdk.BoxManifest, error)
	PreviewApply(ctx context.Context, manifest []byte) (*sdk.ApplyPreview, error)
	Scale(ctx context.Context, box, workload string, replicas int, o sdk.PatchOptions) (*sdk.Result, error)
	SetImage(ctx context.Context, box, workload, image string, o sdk.PatchOptions) (*sdk.Result, error)
	PatchWorkload(ctx context.Context, box, workload string, patch any, o sdk.PatchOptions) (*sdk.Result, error)
	DeleteInstance(ctx context.Context, id string, o sdk.ActionOptions) (*sdk.Result, error)
	Exec(ctx context.Context, instance string, command []string, o sdk.ExecOptions) (*sdk.ExecResult, error)
	StartSession(ctx context.Context, instance string, command []string, o sdk.SessionOptions) (*sdk.Session, error)
	DeleteBox(ctx context.Context, box string, o sdk.ActionOptions) (*sdk.Result, error)
	CreateJoinToken(ctx context.Context, ttl time.Duration) (*sdk.JoinToken, error)
	CordonNode(ctx context.Context, node string) (*sdk.Node, error)
	UncordonNode(ctx context.Context, node string) (*sdk.Node, error)
	PreviewDrain(ctx context.Context, node string) (*sdk.DrainPreview, error)
	DrainNode(ctx context.Context, node string, o sdk.DrainOptions) (*sdk.DrainStatus, error)
	GetDrain(ctx context.Context, node string) (*sdk.DrainStatus, error)
	Rollback(ctx context.Context, box string, toRevision int64, o sdk.ActionOptions) (*sdk.Result, error)
	MigrationTargets(ctx context.Context, instance string) (*sdk.MigrationPlan, error)
	MigrateInstance(ctx context.Context, instance, node string, o sdk.ActionOptions) (*sdk.Result, error)
	GetMigration(ctx context.Context, operation string) (*sdk.Migration, error)
	AbortOperation(ctx context.Context, id, reason string) (*sdk.Operation, error)
	OperationResult(ctx context.Context, id string) (*sdk.Result, error)
}

// Config is what the handler needs.
type Config struct {
	Cluster Cluster
	App     fs.FS // the built web app
	Auth    *auth.Service
	Log     audit.Log
	History *prometheus.Source // of the usage history; can be nil
	Public  *Public            // nil when only this computer opens the portal
	Expires time.Time          // of the portal's own certificate
	Alerts  *alerts.Service
	Server  string // the URL of the master
}

type server struct {
	Config
	checks     checks
	boxes      boxCache
	previewKey []byte
}

// access is who may call a route.
type access int

const (
	anyone    access = iota // no session needed
	signedIn                // also before the first password is changed
	viewers                 // every role
	unlimited               // every role, but no user who is limited to some Boxes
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
		{"POST /api/manifest/preview", operators, s.previewManifest},
		{"POST /api/manifest", operators, s.applyManifest},
		{"GET /api/boxes", viewers, s.listBoxes},
		{"GET /api/boxes/{box}", viewers, s.getBox},
		{"POST /api/boxes/{box}/manifest", operators, s.loadManifest},
		{"GET /api/boxes/{box}/workloads/{workload}", viewers, s.getWorkload},
		{"POST /api/boxes/{box}/workloads/{workload}/scale", operators, s.scale},
		{"POST /api/boxes/{box}/workloads/{workload}/image", operators, s.setImage},
		{"GET /api/boxes/{box}/workloads/{workload}/limits", operators, s.getLimits},
		{"POST /api/boxes/{box}/workloads/{workload}/limits", operators, s.setLimits},
		{"GET /api/boxes/{box}/workloads/{workload}/room", operators, s.room},
		{"GET /api/boxes/{box}/workloads/{workload}/environment", viewers, s.getEnvironment},
		{"POST /api/boxes/{box}/workloads/{workload}/environment", operators, s.setEnvironment},
		{"POST /api/boxes/{box}/workloads/{workload}/environment/reveal", operators, s.reveal},
		{"POST /api/boxes/{box}/workloads/{workload}/restart", operators, s.restart},
		{"DELETE /api/boxes/{box}/workloads/{workload}/instances/{instance}", operators, s.deleteInstance},
		{"POST /api/boxes/{box}/rollback", operators, s.rollback},
		{"POST /api/boxes/{box}/delete", admins, s.deleteBox},
		{"GET /api/boxes/{box}/delete", admins, s.deleteCheck},
		{"GET /api/boxes/{box}/operations/{operation}", operators, s.operation},
		{"GET /api/boxes/{box}/secrets", viewers, s.listSecrets},
		{"GET /api/boxes/{box}/configs", viewers, s.listConfigs},
		{"POST /api/boxes/{box}/configs/{config}", operators, s.setConfig},
		{"DELETE /api/boxes/{box}/configs/{config}", operators, s.deleteConfig},
		{"POST /api/boxes/{box}/configs/{config}/reveal", operators, s.revealKey},
		{"GET /api/boxes/{box}/instances/{instance}", viewers, s.getInstance},
		{"POST /api/boxes/{box}/instances/{instance}/command", admins, s.runCommand},
		{"GET /api/boxes/{box}/instances/{instance}/terminal", admins, s.terminal},
		{"GET /api/boxes/{box}/instances/{instance}/logs", viewers, s.logs},
		{"GET /api/boxes/{box}/instances/{instance}/migration", admins, s.migrationTargets},
		{"POST /api/boxes/{box}/instances/{instance}/migration", admins, s.migrate},
		{"GET /api/boxes/{box}/migrations/{operation}", admins, s.getMigration},
		{"POST /api/boxes/{box}/migrations/{operation}/abort", admins, s.abortMigration},
		{"GET /api/boxes/{box}/revisions", viewers, s.history},
		{"GET /api/boxes/{box}/comparison", viewers, s.compare},
		{"GET /api/boxes/{box}/usage", viewers, s.boxUsage},
		{"GET /api/boxes/{box}/workloads/{workload}/usage", viewers, s.workloadUsage},
		{"GET /api/boxes/{box}/instances/{instance}/usage", viewers, s.instanceUsage},
		{"GET /api/boxes/{box}/volumes/{volume}/usage", viewers, s.volumeUsage},
		{"GET /api/nodes", unlimited, s.listNodes},
		{"GET /api/nodes/{node}/usage", unlimited, s.nodeUsage},
		{"GET /api/nodes/{node}/instances", unlimited, s.nodeInstances},
		{"POST /api/nodes/join-token", admins, s.joinToken},
		{"POST /api/nodes/{node}/cordon", admins, s.cordon},
		{"POST /api/nodes/{node}/uncordon", admins, s.uncordon},
		{"GET /api/nodes/{node}/drain", admins, s.drainStatus},
		{"GET /api/nodes/{node}/drain/preview", admins, s.previewDrain},
		{"POST /api/nodes/{node}/drain", admins, s.drain},
		{"POST /api/volumes", admins, s.createVolume},
		{"GET /api/volumes/{volume}", admins, s.volumeStatus},
		{"GET /api/certificate", admins, s.certificate},
		{"GET /api/users", admins, s.listUsers},
		{"POST /api/users", admins, s.addUser},
		{"GET /api/users/{name}/missing-boxes", admins, s.missingBoxes},
		{"PUT /api/users/{name}", admins, s.changeUser},
		{"DELETE /api/users/{name}", admins, s.deleteUser},
		{"POST /api/users/{name}/password", admins, s.resetPassword},
		{"GET /api/activity", admins, s.activity},
		{"GET /api/alerts", admins, s.getAlerts},
		{"PUT /api/alerts/settings", admins, s.setAlerts},
		{"POST /api/alerts/test", admins, s.testAlerts},
	}
}

// New returns the portal's handler.
func New(cfg Config) http.Handler {
	s := &server{Config: cfg, previewKey: make([]byte, 32)}
	_, _ = rand.Read(s.previewKey) // it never fails
	mux := http.NewServeMux()
	for _, r := range s.routes() {
		mux.HandleFunc(r.pattern, s.guard(r))
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "no such API route")
	})
	mux.Handle("/", webApp(cfg.App))
	return protect(cfg.Public, mux)
}

// protect adds the headers every response needs, and refuses a request that
// Public.admit does not let in.
func protect(public *Public, next http.Handler) http.Handler {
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
		r, refused := public.admit(r)
		if refused != "" {
			writeError(w, http.StatusForbidden, "forbidden", refused)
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
