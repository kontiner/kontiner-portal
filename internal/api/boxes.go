package api

import (
	"errors"
	"net/http"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

// Box is one row of the Boxes page.
type Box struct {
	Name                  string    `json:"name"`
	Revision              int64     `json:"revision"`
	LastSucceededRevision int64     `json:"lastSucceededRevision"` // 0: none yet
	LastOperationPhase    string    `json:"lastOperationPhase"`    // "" when unknown
	Instances             int       `json:"instances"`             // without those being stopped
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

// BoxDetail is the answer of GET /api/boxes/{box}.
type BoxDetail struct {
	Box
	Workloads []Workload `json:"workloads"`
}

// Workload is one row of a Box's workloads. It has no environment: viewers
// must not see the values.
type Workload struct {
	Name      string `json:"name"`
	Image     string `json:"image"`
	Replicas  int    `json:"replicas"`  // wanted
	Instances int    `json:"instances"` // placed, without those being stopped
	Ready     int    `json:"ready"`
}

func (s *server) getBox(w http.ResponseWriter, r *http.Request, u auth.User) {
	name := r.PathValue("box")
	// A Box that the user may not see is answered like one that does not
	// exist, before the cluster is asked, so the answer tells nothing.
	if !auth.ValidBox(name) || !u.MayUseBox(name) {
		noBox(w)
		return
	}
	b, err := s.Cluster.GetBox(r.Context(), name)
	if errors.Is(err, sdk.ErrNotFound) {
		noBox(w)
		return
	}
	if err != nil {
		clusterError(w, r, err)
		return
	}
	out := BoxDetail{Workloads: make([]Workload, 0, len(b.Workloads))}
	out.Box = Box{Name: b.Name, Revision: b.Revision, LastSucceededRevision: b.LastSucceededRevision,
		LastOperationPhase: b.LastOperationPhase, UpdatedAt: b.Updated}
	out.Instances, out.Ready = count(b.Instances)
	for _, wl := range b.Workloads {
		x := Workload{Name: wl.Name, Image: wl.Image, Replicas: wl.Replicas}
		x.Instances, x.Ready = count(wl.Instances)
		out.Workloads = append(out.Workloads, x)
	}
	writeJSON(w, http.StatusOK, out)
}

func noBox(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "not_found", "There is no such Box, or you may not see it.")
}

// count counts instances as the master does in its lists: those being
// stopped are left out.
func count(instances []sdk.Instance) (placed, ready int) {
	for _, in := range instances {
		if in.Stopping {
			continue
		}
		placed++
		if in.Ready {
			ready++
		}
	}
	return placed, ready
}
