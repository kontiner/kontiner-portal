package api

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/auth"
)

// migrating finds the instance in the path. Only one of a workload can go to
// another node: a run of a CronJob ends where it is.
func (s *server) migrating(w http.ResponseWriter, r *http.Request, u auth.User) (*sdk.Box, *sdk.Instance) {
	b, in := s.instance(w, r, u)
	if in != nil && ofPlugin(b, in) {
		writeError(w, http.StatusForbidden, "plugin_managed", "A plugin manages this instance, so it cannot be migrated here.")
		return nil, nil
	}
	return b, in
}

const migrateTooOld = "This version of Kontiner cannot migrate an instance. Upgrade it first."

// migrationTargets says where an instance can go. It changes nothing.
func (s *server) migrationTargets(w http.ResponseWriter, r *http.Request, u auth.User) {
	_, in := s.migrating(w, r, u)
	if in == nil {
		return
	}
	p, err := s.Cluster.MigrationTargets(r.Context(), in.ID)
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, p)
	case errors.Is(err, sdk.ErrNotFound):
		noInstance(w)
	case errors.Is(err, sdk.ErrIncompatible):
		writeError(w, http.StatusBadGateway, "cluster_too_old", migrateTooOld)
	default:
		clusterError(w, r, err)
	}
}

// MigrateRequest is the body of POST /api/boxes/{box}/instances/{instance}/migration.
type MigrateRequest struct {
	Node string `json:"node"`
}

func (s *server) migrate(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, in := s.migrating(w, r, u)
	if in == nil {
		return
	}
	var req MigrateRequest
	if !decode(w, r, &req) {
		return
	}
	nodes, err := s.Cluster.ListNodes(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	known := false
	for _, n := range nodes {
		known = known || n.Name == req.Node
	}
	if !known { // so that it does not go into the log either
		noNode(w)
		return
	}
	s.change(w, r, u, b, b.Revision, "migrate instance", b.Name+"/"+in.Workload, in.ID+" from "+in.Node+" to "+req.Node,
		func(ctx context.Context) (*sdk.Result, error) {
			res, err := s.Cluster.MigrateInstance(ctx, in.ID, req.Node, sdk.ActionOptions{})
			var api *sdk.APIError
			switch {
			case errors.Is(err, sdk.ErrNotFound):
				return nil, errNoInstance
			case errors.Is(err, sdk.ErrIncompatible):
				return nil, &refusal{http.StatusBadGateway, "cluster_too_old", migrateTooOld, "Kontiner is too old"}
			case errors.Is(err, sdk.ErrConflict) && errors.As(err, &api):
				return nil, &refusal{http.StatusConflict, "not_migratable", "Nothing was changed. Kontiner says: " + api.Message, api.Message}
			}
			return res, err
		})
}

// migration loads the migration in the path, if it is one of the Box.
func (s *server) migration(w http.ResponseWriter, r *http.Request, u auth.User) *sdk.Migration {
	box, id := r.PathValue("box"), r.PathValue("operation")
	if !auth.ValidBox(box) || !u.MayUseBox(box) {
		noBox(w)
		return nil
	}
	var m *sdk.Migration
	err := error(sdk.ErrNotFound)
	if operationID.MatchString(id) {
		m, err = s.Cluster.GetMigration(r.Context(), id)
	}
	switch {
	case errors.Is(err, sdk.ErrNotFound) || err == nil && m.Box != box:
		writeError(w, http.StatusNotFound, "not_found", "This Box has no such migration.")
	case errors.Is(err, sdk.ErrIncompatible):
		writeError(w, http.StatusBadGateway, "cluster_too_old", migrateTooOld)
	case err != nil:
		clusterError(w, r, err)
	default:
		return m
	}
	return nil
}

// Migration is the answer of GET /api/boxes/{box}/migrations/{operation}.
type Migration struct {
	*sdk.Migration
	Done bool `json:"done"` // Phase is final
}

func (s *server) getMigration(w http.ResponseWriter, r *http.Request, u auth.User) {
	if m := s.migration(w, r, u); m != nil {
		writeJSON(w, http.StatusOK, Migration{m, sdk.Terminal(m.Phase)})
	}
}

// abortMigration takes a migration back. Its result comes with the migration.
func (s *server) abortMigration(w http.ResponseWriter, r *http.Request, u auth.User) {
	m := s.migration(w, r, u)
	if m == nil {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	record := func(result string) {
		s.Log.Add(ctx, audit.Entry{At: time.Now(), User: u.Name, Action: "abort migration", Target: m.Box + "/" + m.Workload,
			Result: result + ": " + m.Instance + " from " + m.From + " to " + m.To, Source: address(r)})
	}
	_, err := s.Cluster.AbortOperation(ctx, m.Operation, "in the portal, by "+u.Name)
	var down *sdk.TransportError
	switch {
	case err == nil:
		record("accepted")
		writeJSON(w, http.StatusAccepted, Started{Operation: m.Operation})
	case errors.Is(err, sdk.ErrConflict):
		record("refused: too late")
		writeError(w, http.StatusConflict, "too_late", "It is too late to abort: the new instance is ready, or the migration has ended.")
	case errors.As(err, &down):
		record("unknown: the master did not answer")
		clusterError(w, r, err)
	default:
		record("failed: the master answered with an error")
		clusterError(w, r, err)
	}
}
