package api

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

// Secret is a Secret without its values. The portal only ever asks the
// master for the names of its keys, so it has no values to give away.
type Secret struct {
	Name      string    `json:"name"`
	Keys      []string  `json:"keys"`
	Synced    bool      `json:"synced"` // by a plugin, from Vault
	UpdatedAt time.Time `json:"updatedAt,omitzero"`
}

func (s *server) listSecrets(w http.ResponseWriter, r *http.Request, u auth.User) {
	b := s.box(w, r, u)
	if b == nil {
		return
	}
	secrets, err := s.Cluster.ListSecrets(r.Context(), b.Name)
	if err != nil {
		clusterError(w, r, err)
		return
	}
	out := make([]Secret, 0, len(secrets))
	for _, x := range secrets {
		out = append(out, Secret{Name: x.Name, Keys: append([]string{}, x.Keys...), Synced: x.Source != "", UpdatedAt: x.UpdatedAt})
	}
	for _, x := range out {
		slices.Sort(x.Keys)
	}
	slices.SortFunc(out, func(a, b Secret) int { return strings.Compare(a.Name, b.Name) })
	writeJSON(w, http.StatusOK, out)
}

// InstanceDetail is one instance, of a workload or of a CronJob.
type InstanceDetail struct {
	Instance
	Workload string `json:"workload,omitempty"`
	CronJob  string `json:"cronJob,omitempty"`
	Plugin   bool   `json:"plugin,omitempty"` // a plugin manages it
}

func (s *server) getInstance(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, in := s.instance(w, r, u)
	if in == nil {
		return
	}
	out := InstanceDetail{Instance: instance(*in), Plugin: ofPlugin(b, in)}
	if slices.ContainsFunc(b.Workloads, func(wl sdk.Workload) bool { return wl.Name == in.Workload }) {
		out.Workload = in.Workload
	} else {
		out.CronJob = in.Workload
	}
	writeJSON(w, http.StatusOK, out)
}
