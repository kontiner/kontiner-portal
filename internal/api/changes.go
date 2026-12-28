package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"regexp"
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
	Operation string `json:"operation"` // rolls it out
}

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
	e := audit.Entry{User: u.Name, Action: "scale", Target: b.Name + "/" + wl.Name, Source: address(r)}
	change := fmt.Sprintf("replicas %d -> %d", wl.Replicas, *req.Replicas)
	refuse := func(status int, code, message, why string) {
		e.At, e.Result = time.Now(), "refused: "+change+": "+why
		s.Log.Add(r.Context(), e)
		writeError(w, status, code, message)
	}
	const changed = "This Box has changed in the meantime, so your change was not made. Check the number again."
	switch {
	case pluginBox(b.Name):
		refuse(http.StatusForbidden, "plugin_managed", "A plugin manages this Box, so it cannot be changed here.", "managed by a plugin")
		return
	case b.Name == portalBox && !u.Role.AtLeast(auth.Admin):
		refuse(http.StatusForbidden, "forbidden", "Only an admin may change the portal's own Box.", "the portal's own Box")
		return
	case b.Revision != req.Revision: // so the log's old number is right
		refuse(http.StatusConflict, "box_changed", changed, "the Box had changed")
		return
	}
	// Also when the browser goes away: the master may have the request already.
	res, err := s.Cluster.Scale(context.WithoutCancel(r.Context()), b.Name, wl.Name, *req.Replicas, sdk.PatchOptions{IfRevision: req.Revision})
	var down *sdk.TransportError
	var api *sdk.APIError
	switch {
	case err == nil:
		e.At = time.Now()
		s.Log.Start(r.Context(), e, res.OperationID, change)
		writeJSON(w, http.StatusAccepted, Started{res.OperationID})
	case errors.Is(err, sdk.ErrPrecondition):
		refuse(http.StatusConflict, "box_changed", changed, "the Box had changed")
	case errors.Is(err, sdk.ErrConflict):
		refuse(http.StatusConflict, "box_busy", "Another change of this Box is still in progress. Try again when it has ended.", "another change was in progress")
	case errors.Is(err, sdk.ErrInvalid) && errors.As(err, &api):
		if strings.Contains(api.Message, "is the agent of plugin") { // the SDK has no other sign of it
			refuse(http.StatusForbidden, "plugin_managed", "A plugin manages this workload, so it cannot be changed here.", "managed by a plugin")
			return
		}
		log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
		message := "The master refused this number."
		if len(api.Problems) > 0 {
			message = "The master refused this: " + strings.Join(api.Problems, "; ")
		}
		refuse(http.StatusBadRequest, "invalid", message, "not valid")
	case errors.As(err, &down):
		log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
		e.At, e.Result = time.Now(), "unknown: "+change+": the master did not answer"
		s.Log.Add(r.Context(), e)
		writeError(w, http.StatusBadGateway, "result_unknown", "The master did not answer. The change may have been made: check the workload before you try again.")
	default:
		e.At, e.Result = time.Now(), "failed: "+change+": the master answered with an error"
		s.Log.Add(r.Context(), e)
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
