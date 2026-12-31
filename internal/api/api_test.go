package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

type fakeCluster struct {
	nodes     []sdk.Node
	workloads []sdk.WorkloadSummary
	instances []sdk.Instance
	cronJobs  []sdk.CronJob
	// Each fails one list.
	workloadsErr, instancesErr error
	boxes                      []sdk.BoxSummary
	err                        error
}

func (f fakeCluster) Logs(context.Context, sdk.LogOptions) (*sdk.Logs, error) {
	return &sdk.Logs{}, f.err
}

func (f fakeCluster) ListRevisions(context.Context, string, sdk.RevisionOptions) (*sdk.RevisionPage, error) {
	return &sdk.RevisionPage{}, f.err
}

func (f fakeCluster) ListBoxes(context.Context) ([]sdk.BoxSummary, error) { return f.boxes, f.err }
func (f fakeCluster) ListWorkloads(context.Context) ([]sdk.WorkloadSummary, error) {
	return f.workloads, errors.Join(f.err, f.workloadsErr)
}

func (f fakeCluster) ListInstances(context.Context) ([]sdk.Instance, error) {
	return f.instances, errors.Join(f.err, f.instancesErr)
}

func (f fakeCluster) ListCronJobs(context.Context) ([]sdk.CronJob, error) { return f.cronJobs, f.err }
func (f fakeCluster) ListAutoscalers(context.Context) ([]sdk.Autoscaler, error) {
	return nil, errors.Join(f.err, sdk.ErrNotFound) // an older master
}
func (f fakeCluster) ListServices(context.Context) ([]sdk.Service, error)  { return nil, f.err }
func (f fakeCluster) ListIngresses(context.Context) ([]sdk.Ingress, error) { return nil, f.err }
func (f fakeCluster) ListVolumes(context.Context) ([]sdk.Volume, error)    { return nil, f.err }
func (f fakeCluster) CreateVolume(context.Context, string, string) (*sdk.VolumeRequest, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}
func (f fakeCluster) ListNodes(context.Context) ([]sdk.Node, error) { return f.nodes, f.err }
func (f fakeCluster) Apply(context.Context, []byte, sdk.ApplyOptions) (*sdk.Result, error) {
	return nil, &sdk.APIError{Status: 400, Code: "invalid"}
}
func (f fakeCluster) GetManifest(context.Context, string) (*sdk.BoxManifest, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}
func (f fakeCluster) PreviewApply(context.Context, []byte) (*sdk.ApplyPreview, error) {
	return nil, &sdk.APIError{Status: 400, Code: "invalid"}
}
func (f fakeCluster) Scale(context.Context, string, string, int, sdk.PatchOptions) (*sdk.Result, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}
func (f fakeCluster) SetImage(context.Context, string, string, string, sdk.PatchOptions) (*sdk.Result, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}
func (f fakeCluster) PatchWorkload(context.Context, string, string, any, sdk.PatchOptions) (*sdk.Result, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}
func (f fakeCluster) Exec(context.Context, string, []string, sdk.ExecOptions) (*sdk.ExecResult, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}
func (f fakeCluster) StartSession(context.Context, string, []string, sdk.SessionOptions) (*sdk.Session, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}
func (f fakeCluster) ListConfigs(context.Context) ([]sdk.ConfigSummary, error) { return nil, nil }
func (f fakeCluster) GetConfig(context.Context, string, string) (*sdk.BoxConfig, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}
func (f fakeCluster) SetConfigAt(context.Context, string, string, string, map[string]string) (*sdk.ConfigChange, error) {
	return nil, &sdk.APIError{Status: 400, Code: "invalid"}
}
func (f fakeCluster) DeleteConfigAt(context.Context, string, string, string) error {
	return &sdk.APIError{Status: 400, Code: "invalid"}
}
func (f fakeCluster) ListSecrets(context.Context, string) ([]sdk.SecretMetadata, error) {
	return nil, f.err
}

func (f fakeCluster) Rollback(context.Context, string, int64, sdk.ActionOptions) (*sdk.Result, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}

func (f fakeCluster) CreateJoinToken(context.Context, time.Duration) (*sdk.JoinToken, error) {
	return &sdk.JoinToken{}, f.err
}

func (f fakeCluster) CordonNode(context.Context, string) (*sdk.Node, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}

func (f fakeCluster) PreviewDrain(context.Context, string) (*sdk.DrainPreview, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}

func (f fakeCluster) DrainNode(context.Context, string, sdk.DrainOptions) (*sdk.DrainStatus, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}

func (f fakeCluster) GetDrain(context.Context, string) (*sdk.DrainStatus, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}

func (f fakeCluster) UncordonNode(context.Context, string) (*sdk.Node, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}

func (f fakeCluster) DeleteBox(context.Context, string, sdk.ActionOptions) (*sdk.Result, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}

func (f fakeCluster) DeleteInstance(context.Context, string, sdk.ActionOptions) (*sdk.Result, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}

func (f fakeCluster) MigrationTargets(context.Context, string) (*sdk.MigrationPlan, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}

func (f fakeCluster) MigrateInstance(context.Context, string, string, sdk.ActionOptions) (*sdk.Result, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}

func (f fakeCluster) GetMigration(context.Context, string) (*sdk.Migration, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}

func (f fakeCluster) AbortOperation(context.Context, string, string) (*sdk.Operation, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}

func (f fakeCluster) OperationResult(context.Context, string) (*sdk.Result, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}
func (f fakeCluster) GetBox(context.Context, string) (*sdk.Box, error) {
	return nil, &sdk.APIError{Status: 404, Code: "not_found"}
}

var app = fstest.MapFS{
	"200.html":                  {Data: []byte("<title>app</title>")},
	"favicon.svg":               {Data: []byte("<svg/>")},
	"_app/immutable/start.x.js": {Data: []byte("start")},
}

// handler is the portal as the user viewer sees it.
func handler(t *testing.T, cluster Cluster, app fstest.MapFS) http.Handler {
	t.Helper()
	p := newPortal(t, cluster)
	_, tokens, err := p.cfg.Auth.SignIn(t.Context(), "viewer", password, "test")
	if err != nil {
		t.Fatal(err)
	}
	cfg := p.cfg
	cfg.App = app
	h := New(cfg)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.AddCookie(&http.Cookie{Name: accessCookie, Value: tokens.Access})
		h.ServeHTTP(w, r)
	})
}

func get(h http.Handler, method, target, host string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, target, nil)
	r.Host = host
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestListBoxes(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 25, 7, 3, 27, 0, time.UTC)
	h := handler(t, fakeCluster{boxes: []sdk.BoxSummary{{Name: "shop", Revision: 4, LastSucceededRevision: 3, LastOperation: "op-1",
		LastOperationPhase: "Failed", Instances: 2, Ready: 1, UpdatedAt: at}}}, app)
	w := get(h, "GET", "/api/boxes", "localhost:8080")
	want := `{"items":[{"name":"shop","revision":4,"lastSucceededRevision":3,"lastOperationPhase":"Failed","instances":2,"ready":1,"updatedAt":"2026-12-25T07:03:27Z",` +
		`"cpu":{"used":0,"partial":false,"requested":0,"limit":0},"memory":{"used":0,"partial":false,"requested":0,"limit":0}}],"total":1,"page":1,"pageSize":50,"all":1}`
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != want {
		t.Errorf("%d %s\nwant %s", w.Code, w.Body, want)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control %q", w.Header().Get("Cache-Control"))
	}
	// No Boxes is an empty list, not null.
	if w = get(handler(t, fakeCluster{}, app), "GET", "/api/boxes", "localhost"); strings.TrimSpace(w.Body.String()) != `{"items":[],"total":0,"page":1,"pageSize":50,"all":0}` {
		t.Errorf("empty: %s", w.Body)
	}
}

func TestClusterErrorsHideDetails(t *testing.T) {
	t.Parallel()
	for code, err := range map[string]error{
		"cluster_unreachable": &sdk.TransportError{Err: errors.New("dial tcp 10.1.2.3:6443: refused")},
		"cluster_refused":     &sdk.APIError{Status: 401, Code: "unauthenticated", Message: "identity 10.1.2.3 revoked"},
		"cluster_error":       &sdk.APIError{Status: 500, Code: "internal", Message: "10.1.2.3"},
	} {
		w := get(handler(t, fakeCluster{err: err}, app), "GET", "/api/boxes", "localhost")
		var b ErrorBody
		if jerr := json.Unmarshal(w.Body.Bytes(), &b); jerr != nil || w.Code != http.StatusBadGateway || b.Error.Code != code || b.Error.Message == "" {
			t.Errorf("%s: %d %s", code, w.Code, w.Body)
		}
		if strings.Contains(w.Body.String(), "10.1.2.3") {
			t.Errorf("%s reveals an internal address: %s", code, w.Body)
		}
	}
}

func TestOnlyLocalHost(t *testing.T) {
	t.Parallel()
	h := handler(t, fakeCluster{}, app)
	for host, want := range map[string]int{
		"localhost:8080": 200, "LOCALHOST": 200, "127.0.0.1:8080": 200, "[::1]:8080": 200, "[::1]": 200,
		"evil.example": 403, "localhost.evil.example:8080": 403, "192.168.1.5:8080": 403, "": 403,
	} {
		for _, path := range []string{"/api/boxes", "/"} {
			if w := get(h, "GET", path, host); w.Code != want {
				t.Errorf("Host %q %s: %d, want %d", host, path, w.Code, want)
			}
		}
	}
}

func TestRoutes(t *testing.T) {
	t.Parallel()
	h := handler(t, fakeCluster{}, app)
	for _, c := range []struct {
		method, path string
		code         int
		body, cache  string
	}{
		{"GET", "/", 200, "<title>app</title>", "no-cache"},
		{"GET", "/boxes/shop", 200, "<title>app</title>", "no-cache"},
		{"GET", "/favicon.svg", 200, "<svg/>", "no-cache"},
		{"GET", "/_app/immutable/start.x.js", 200, "start", "public, max-age=31536000, immutable"},
		{"GET", "/_app/immutable/old.js", 404, "", ""},
		{"GET", "/api/nothing", 404, "not_found", "no-store"},
		{"POST", "/api/boxes", 404, "not_found", "no-store"},
		{"POST", "/", 405, "", ""},
	} {
		w := get(h, c.method, c.path, "localhost")
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.body) || (c.cache != "" && w.Header().Get("Cache-Control") != c.cache) {
			t.Errorf("%s %s: %d %q %q", c.method, c.path, w.Code, w.Header().Get("Cache-Control"), w.Body)
		}
		if w.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(w.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
			t.Errorf("%s %s: security headers missing", c.method, c.path)
		}
	}
	if w := get(handler(t, fakeCluster{}, fstest.MapFS{}), "GET", "/", "localhost"); w.Code != 404 || !strings.Contains(w.Body.String(), "make build") {
		t.Errorf("app not built: %d %s", w.Code, w.Body)
	}
}
