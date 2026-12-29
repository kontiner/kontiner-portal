package api

import (
	"context"
	"errors"
	"log"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/auth"
)

// NewVolume is the body of POST /api/volumes.
type NewVolume struct {
	Name string `json:"name"`
	Node string `json:"node"`
	// Size is what the user expects to store, in bytes. The node must have
	// that much free disk now. It is no limit: Kontiner has none.
	Size int64 `json:"size"`
}

// VolumeStatus is the answer of GET /api/volumes/{volume}.
type VolumeStatus struct {
	Status string   `json:"status"`
	Nodes  []string `json:"nodes"` // that have it
}

// volumeName is what the master accepts.
var volumeName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func (s *server) volumeStatus(w http.ResponseWriter, r *http.Request, _ auth.User) {
	volumes, err := s.Cluster.ListVolumes(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	i := slices.IndexFunc(volumes, func(v sdk.Volume) bool { return v.Name == r.PathValue("volume") })
	if i < 0 {
		writeError(w, http.StatusNotFound, "not_found", "There is no such volume.")
		return
	}
	writeJSON(w, http.StatusOK, VolumeStatus{Status: volumes[i].Status, Nodes: append([]string{}, volumes[i].Nodes...)})
}

// createVolume asks a node to create an empty volume. The master would also
// ask a node that is down or full, so the portal looks at the node first.
func (s *server) createVolume(w http.ResponseWriter, r *http.Request, u auth.User) {
	var req NewVolume
	if !decode(w, r, &req) {
		return
	}
	switch {
	case !volumeName.MatchString(req.Name):
		writeError(w, http.StatusBadRequest, "invalid_name", "A volume name has 1 to 63 lowercase letters, digits, and dashes, and no dash at either end.")
		return
	case req.Size <= 0:
		writeError(w, http.StatusBadRequest, "invalid_size", "Give the expected size, above 0.")
		return
	}
	nodes, err := s.Cluster.ListNodes(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	i := slices.IndexFunc(nodes, func(n sdk.Node) bool { return n.Name == req.Node })
	if i < 0 {
		writeError(w, http.StatusNotFound, "no_node", "There is no such node.")
		return
	}
	volumes, err := s.Cluster.ListVolumes(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	record := func(result string) {
		s.Log.Add(r.Context(), audit.Entry{At: time.Now(), User: u.Name, Action: "create volume", Target: req.Name + " on " + req.Node, Result: result, Source: address(r)})
	}
	exists := &refusal{http.StatusConflict, "volume_exists", "There is a volume with this name already.", "the name is taken"}
	no := unfit(nodes[i], req.Size)
	// A Box may declare a volume that no node has: that one can be created.
	if slices.ContainsFunc(volumes, func(v sdk.Volume) bool {
		return v.Name == req.Name && (v.RequestedOn != "" || len(v.Nodes) > 0)
	}) {
		no = exists
	}
	if no == nil {
		// Also when the browser goes away: the master may have the request already.
		_, err = s.Cluster.CreateVolume(context.WithoutCancel(r.Context()), req.Name, req.Node)
	}
	switch {
	case errors.Is(err, sdk.ErrConflict): // someone else was faster
		no = exists
	case errors.Is(err, sdk.ErrNotFound):
		no = &refusal{http.StatusNotFound, "no_node", "There is no such node.", "no such node"}
	}
	var down *sdk.TransportError
	switch {
	case no != nil:
		record("refused: " + no.why)
		writeError(w, no.status, no.code, no.message)
	case err == nil:
		record("requested")
		w.WriteHeader(http.StatusNoContent)
	case errors.As(err, &down):
		log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
		record("unknown: the master did not answer")
		writeError(w, http.StatusBadGateway, "result_unknown", "The master did not answer. The volume may have been created: try the same name again to see.")
	default:
		record("failed: the master answered with an error")
		clusterError(w, r, err)
	}
}

// unfit says why a new volume of this size should not go on n, or nil.
func unfit(n sdk.Node, size int64) *refusal {
	unavailable := func(message, why string) *refusal {
		return &refusal{http.StatusConflict, "node_unavailable", message, why}
	}
	switch {
	case !n.Ready(time.Now()):
		return unavailable("This node is not ready.", "the node was not ready")
	case n.Cordoned || n.Draining:
		return unavailable("This node takes no new instances, so nothing could use the volume. Uncordon it first.", "the node was cordoned")
	case n.DiskPressure:
		return &refusal{http.StatusConflict, "no_room", "The disk of this node is almost full.", "the disk was almost full"}
	case n.Usage != nil && n.Usage.DiskBytes == 0: // the worker could not read it
		return unavailable("The free disk of this node is not known.", "the free disk was not known")
	case size > n.FreeDiskBytes:
		return &refusal{http.StatusConflict, "no_room", "This node has less free disk than the expected size.", "too little free disk"}
	}
	return nil
}
