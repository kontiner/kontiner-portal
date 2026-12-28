package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/auth"
)

const (
	portalBox   = "portal" // the portal's own Box: only an admin may change it
	maxReplicas = 1000     // against a slip of the finger; the master has no limit
)

// pluginBox: Kontiner keeps these names for the Boxes that plugins install.
func pluginBox(name string) bool { return strings.HasPrefix(name, "plugin-") }

// ScaleRequest is the body of POST /api/boxes/{box}/workloads/{workload}/scale.
type ScaleRequest struct {
	Replicas *int `json:"replicas"`
	// Revision is the Box's when the user decided. When the Box has changed
	// since, nothing is changed.
	Revision int64 `json:"revision"`
}

// Started is the answer to a change that the master has accepted.
type Started struct {
	Operation string `json:"operation"`       // rolls it out; "" when there is none
	Later     bool   `json:"later,omitempty"` // it rolls out after a change in progress
}

// settled is not a failure: the master did what it was asked, and gave no
// operation to follow.
type settled struct {
	result, why string // for the log
	later       bool
}

func (e *settled) Error() string { return e.result }

// refusal is why the master or the portal does not make a change.
type refusal struct {
	status        int
	code, message string
	why           string // for the log
}

func (e *refusal) Error() string { return e.why }

func (s *server) scale(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, wl := s.workload(w, r, u)
	if wl == nil {
		return
	}
	var req ScaleRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Replicas == nil || *req.Replicas < 0 || *req.Replicas > maxReplicas || req.Revision < 1 {
		writeError(w, http.StatusBadRequest, "invalid", fmt.Sprintf("Give the Box's revision, and replicas from 0 to %d.", maxReplicas))
		return
	}
	s.change(w, r, u, b, req.Revision, "scale", b.Name+"/"+wl.Name, fmt.Sprintf("replicas %d -> %d", wl.Replicas, *req.Replicas),
		func(ctx context.Context) (*sdk.Result, error) {
			return s.Cluster.Scale(ctx, b.Name, wl.Name, *req.Replicas, sdk.PatchOptions{IfRevision: req.Revision})
		})
}

// ImageRequest is the body of POST /api/boxes/{box}/workloads/{workload}/image.
type ImageRequest struct {
	Image    string `json:"image"`
	Revision int64  `json:"revision"` // as in ScaleRequest
}

// imageName is what Kontiner takes as an image. The master checks it again;
// here it keeps anything else, such as a pasted password, out of the log.
var imageName = regexp.MustCompile(`^[a-z0-9][a-z0-9.\-]*(:[0-9]+)?/[a-z0-9._/\-]+(:[A-Za-z0-9._\-]{1,128})?(@sha256:[a-f0-9]{64})?$`)

func (s *server) setImage(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, wl := s.workload(w, r, u)
	if wl == nil {
		return
	}
	var req ImageRequest
	if !decode(w, r, &req) {
		return
	}
	switch {
	case req.Revision < 1:
		writeError(w, http.StatusBadRequest, "invalid", "Give the Box's revision.")
		return
	case len(req.Image) > 512 || !imageName.MatchString(req.Image):
		writeError(w, http.StatusBadRequest, "invalid", "Give the image with its registry, such as registry.example/web:1.2 or registry.example/web@sha256:… with all 64 digits.")
		return
	case req.Image == wl.Image && req.Revision == b.Revision:
		writeError(w, http.StatusBadRequest, "invalid", "The workload has this image already.")
		return
	}
	s.change(w, r, u, b, req.Revision, "change image", b.Name+"/"+wl.Name, fmt.Sprintf("image %s -> %s", wl.Image, req.Image),
		func(ctx context.Context) (*sdk.Result, error) {
			return s.Cluster.SetImage(ctx, b.Name, wl.Name, req.Image, sdk.PatchOptions{IfRevision: req.Revision})
		})
}

// RestartRequest is the body of POST /api/boxes/{box}/workloads/{workload}/restart.
type RestartRequest struct {
	Revision int64 `json:"revision"` // as in ScaleRequest
}

func (s *server) restart(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, wl := s.workload(w, r, u)
	if wl == nil {
		return
	}
	var req RestartRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Revision < 1 {
		writeError(w, http.StatusBadRequest, "invalid", "Give the Box's revision.")
		return
	}
	s.change(w, r, u, b, req.Revision, "restart", b.Name+"/"+wl.Name, fmt.Sprintf("all instances, from revision %d", req.Revision),
		func(ctx context.Context) (*sdk.Result, error) {
			// What RestartWorkload does, which has no condition on the revision.
			patch := map[string]any{"restartedAt": time.Now().UTC().Format(time.RFC3339Nano)}
			return s.Cluster.PatchWorkload(ctx, b.Name, wl.Name, patch, sdk.PatchOptions{IfRevision: req.Revision})
		})
}

// agentOfPlugin is in the master's refusal to change a plugin's agent; the
// SDK has no other sign of it in an error.
const agentOfPlugin = "is the agent of plugin"

var errPlugin, errNoInstance, errStopping = errors.New("managed by a plugin"), errors.New("no such instance"), errors.New("already stopping")

// deleteInstance deletes one instance; Kontiner puts a new one in its place.
// The path names the Box and the workload too, and all three must match. A
// new instance never has the ID of an old one, so what replaced this one in
// the meantime stays.
func (s *server) deleteInstance(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, wl := s.workload(w, r, u)
	if wl == nil {
		return
	}
	i := slices.IndexFunc(wl.Instances, func(in sdk.Instance) bool { return in.ID == r.PathValue("instance") })
	if i < 0 {
		noInstance(w)
		return
	}
	id := wl.Instances[i].ID
	s.change(w, r, u, b, b.Revision, "delete instance", b.Name+"/"+wl.Name, id, func(ctx context.Context) (*sdk.Result, error) {
		if wl.Plugin != "" { // the master itself allows this
			return nil, errPlugin
		}
		res, err := s.Cluster.DeleteInstance(ctx, id, sdk.ActionOptions{})
		switch {
		case errors.Is(err, sdk.ErrNotFound):
			return nil, errNoInstance
		case errors.Is(err, sdk.ErrConflict):
			return nil, errStopping
		case err == nil && res.OperationID == "":
			return nil, &settled{"accepted", "a change in progress replaces it", false}
		}
		return res, err
	})
}

// RollbackRequest is the body of POST /api/boxes/{box}/rollback.
type RollbackRequest struct {
	To       int64 `json:"to"`       // the earlier revision to return to
	Revision int64 `json:"revision"` // as in ScaleRequest
}

func (s *server) rollback(w http.ResponseWriter, r *http.Request, u auth.User) {
	b := s.box(w, r, u)
	if b == nil {
		return
	}
	var req RollbackRequest
	if !decode(w, r, &req) {
		return
	}
	if req.To < 1 || req.To >= req.Revision {
		writeError(w, http.StatusBadRequest, "invalid", "Give the Box's revision, and an earlier one to return to.")
		return
	}
	s.change(w, r, u, b, req.Revision, "roll back", b.Name, fmt.Sprintf("revision %d to the content of %d", req.Revision, req.To),
		func(ctx context.Context) (*sdk.Result, error) {
			res, err := s.Cluster.Rollback(ctx, b.Name, req.To, sdk.ActionOptions{IfRevision: req.Revision})
			if errors.Is(err, sdk.ErrNotFound) {
				return nil, errNoRevision
			}
			return res, err
		})
}

var errNoRevision = errors.New("the Box has no such revision")

// change checks that u may change b, and that b is still at the revision that
// u saw. Then it asks the master with do, records it, and answers.
func (s *server) change(w http.ResponseWriter, r *http.Request, u auth.User, b *sdk.Box, revision int64, action, target, change string, do func(context.Context) (*sdk.Result, error)) {
	record := func(result string) {
		s.Log.Add(r.Context(), audit.Entry{At: time.Now(), User: u.Name, Action: action, Target: target, Result: result, Source: address(r)})
	}
	refuse := func(status int, code, message, why string) {
		record("refused: " + change + ": " + why)
		writeError(w, status, code, message)
	}
	const changed = "This Box has changed in the meantime, so your change was not made. Check it again."
	switch {
	case pluginBox(b.Name):
		refuse(http.StatusForbidden, "plugin_managed", "A plugin manages this Box, so it cannot be changed here.", "managed by a plugin")
		return
	case b.Name == portalBox && !u.Role.AtLeast(auth.Admin):
		refuse(http.StatusForbidden, "forbidden", "Only an admin may change the portal's own Box.", "the portal's own Box")
		return
	case b.Revision != revision: // so what the log says about before is right
		refuse(http.StatusConflict, "box_changed", changed, "the Box had changed")
		return
	}
	// Also when the browser goes away: the master may have the request already.
	res, err := do(context.WithoutCancel(r.Context()))
	var down *sdk.TransportError
	var api *sdk.APIError
	var refused *refusedManifest
	var done *settled
	var no *refusal
	switch {
	case errors.As(err, &done):
		record(done.result + ": " + change + ": " + done.why)
		writeJSON(w, http.StatusAccepted, Started{Later: done.later})
	case errors.As(err, &no):
		refuse(no.status, no.code, no.message, no.why)
	case errors.As(err, &refused):
		refuse(http.StatusBadRequest, "invalid", refused.message, "not valid")
	case errors.Is(err, errPlugin):
		refuse(http.StatusForbidden, "plugin_managed", "A plugin manages this workload, so it cannot be changed here.", "managed by a plugin")
	case errors.Is(err, errNoInstance):
		refuse(http.StatusNotFound, "no_instance", "This instance no longer exists. It may have been replaced.", "no such instance")
	case errors.Is(err, errStopping):
		refuse(http.StatusConflict, "stopping", "This instance is already stopping.", "already stopping")
	case err == nil:
		s.Log.Start(r.Context(), audit.Entry{At: time.Now(), User: u.Name, Action: action, Target: target, Source: address(r)}, res.OperationID, change)
		writeJSON(w, http.StatusAccepted, Started{Operation: res.OperationID})
	case errors.Is(err, errNoRevision):
		refuse(http.StatusNotFound, "no_revision", "Kontiner no longer has this revision.", "no such revision")
	case errors.Is(err, sdk.ErrIncompatible):
		refuse(http.StatusBadGateway, "cluster_too_old", "This version of Kontiner cannot make this change safely. Upgrade it first.", "Kontiner is too old")
	case errors.Is(err, sdk.ErrPrecondition):
		refuse(http.StatusConflict, "box_changed", changed, "the Box had changed")
	case errors.Is(err, sdk.ErrConflict):
		refuse(http.StatusConflict, "box_busy", "Another change of this Box is still in progress. Try again when it has ended.", "another change was in progress")
	case errors.Is(err, sdk.ErrInvalid) && errors.As(err, &api):
		if strings.Contains(api.Message, agentOfPlugin) {
			refuse(http.StatusForbidden, "plugin_managed", "A plugin manages this workload, so it cannot be changed here.", "managed by a plugin")
			return
		}
		log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
		message := "The master refused this change."
		if len(api.Problems) > 0 {
			message = "The master refused this: " + strings.Join(api.Problems, "; ")
		}
		refuse(http.StatusBadRequest, "invalid", message, "not valid")
	case errors.As(err, &down):
		log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
		record("unknown: " + change + ": the master did not answer")
		writeError(w, http.StatusBadGateway, "result_unknown", "The master did not answer. The change may have been made: check before you try again.")
	default:
		record("failed: " + change + ": the master answered with an error")
		clusterError(w, r, err)
	}
}

// Operation is the answer of GET /api/boxes/{box}/operations/{operation}.
type Operation struct {
	Phase  string `json:"phase"`
	Done   bool   `json:"done"`   // Phase is final
	Reason string `json:"reason"` // why it failed, or ""
}

var operationID = regexp.MustCompile(`^[A-Za-z0-9-]{1,128}$`)

func (s *server) operation(w http.ResponseWriter, r *http.Request, u auth.User) {
	box, id := r.PathValue("box"), r.PathValue("operation")
	if !auth.ValidBox(box) || !u.MayUseBox(box) {
		noBox(w)
		return
	}
	var res *sdk.Result
	err := error(sdk.ErrNotFound)
	if operationID.MatchString(id) {
		res, err = s.Cluster.OperationResult(r.Context(), id)
	}
	// Another Box's operation is answered like one that does not exist.
	if errors.Is(err, sdk.ErrNotFound) || err == nil && res.Box != box {
		writeError(w, http.StatusNotFound, "not_found", "This Box has no such operation.")
		return
	}
	if err != nil {
		clusterError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, Operation{Phase: res.Phase, Done: sdk.Terminal(res.Phase), Reason: res.Reason})
}

// Follow records the result of every change in the activity log, also when
// the user has closed the page or the portal was restarted. It looks at
// unfinished operations each interval, until ctx ends.
func Follow(ctx context.Context, cluster Cluster, activity audit.Log, interval time.Duration) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
		ids, err := activity.Unfinished(ctx)
		for _, id := range ids {
			var res *sdk.Result
			result := ""
			switch res, err = cluster.OperationResult(ctx, id); {
			case errors.Is(err, sdk.ErrNotFound):
				result = "unknown, the master no longer has the operation"
			case err != nil:
				err = nil // the pages show it when the master is down; ask again
			case sdk.Terminal(res.Phase):
				result = strings.ToLower(res.Phase)
			}
			if result != "" {
				err = activity.Finish(ctx, id, time.Now(), result)
			}
			if err != nil {
				break
			}
		}
		if err != nil && ctx.Err() == nil {
			log.Printf("portal: activity log: %v", err)
		}
	}
}
