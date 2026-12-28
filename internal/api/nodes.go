package api

import (
	"net/http"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

// Node is one row of the Nodes page. Its address and labels are left out, and
// so is what instances have reserved: the master's list always says 0 there.
type Node struct {
	Name string `json:"name"`
	Arch string `json:"arch"`
	// Ready: it reported lately and is not fenced, as in kt get nodes.
	Ready         bool          `json:"ready"`
	Cordoned      bool          `json:"cordoned"`
	Draining      bool          `json:"draining"`
	Fenced        bool          `json:"fenced"`
	DiskPressure  bool          `json:"diskPressure"`
	LastHeartbeat time.Time     `json:"lastHeartbeat,omitzero"`
	Allocatable   sdk.Resources `json:"allocatable"`
	FreeDiskBytes int64         `json:"freeDiskBytes"`
	AgentVersion  string        `json:"agentVersion"`
}

// NodeList is the answer of GET /api/nodes.
type NodeList struct {
	Items []Node `json:"items"`
}

func (s *server) listNodes(w http.ResponseWriter, r *http.Request, _ auth.User) {
	nodes, err := s.Cluster.ListNodes(r.Context())
	if err != nil {
		clusterError(w, r, err)
		return
	}
	now := time.Now()
	out := NodeList{Items: make([]Node, 0, len(nodes))}
	for _, n := range nodes {
		out.Items = append(out.Items, Node{Name: n.Name, Arch: n.Arch, Ready: n.Ready(now), Cordoned: n.Cordoned,
			Draining: n.Draining, Fenced: n.Fenced, DiskPressure: n.DiskPressure, LastHeartbeat: n.LastHeartbeat,
			Allocatable: n.Allocatable, FreeDiskBytes: n.FreeDiskBytes, AgentVersion: n.AgentVersion})
	}
	writeJSON(w, http.StatusOK, out)
}
