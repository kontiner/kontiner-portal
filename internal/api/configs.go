package api

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/auth"
)

// Kontiner's own limits on a Config.
const (
	maxConfigKeys  = 64
	maxConfigBytes = 128 << 10 // keys and values together
	maxConfigBody  = 1 << 20   // JSON can need more bytes than the values
)

var configKey = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.\-]{0,127}$`)

// BoxConfig has the names of the keys and never a value: although a Config is
// not meant for them, a value can be a password.
type BoxConfig struct {
	Name   string   `json:"name"`
	Keys   []string `json:"keys"`
	Synced bool     `json:"synced"` // by a plugin, from Vault: nobody changes it here
	// Version is what a change is for. It is "" when the master is too old to
	// change a Config only if it is still the same; then nobody can here.
	Version   string    `json:"version"`
	UpdatedAt time.Time `json:"updatedAt"`
	Workloads []string  `json:"workloads"` // that use it
}

func (s *server) listConfigs(w http.ResponseWriter, r *http.Request, u auth.User) {
	b := s.box(w, r, u)
	if b == nil {
		return
	}
	all, err := s.Cluster.ListConfigs(r.Context()) // of every Box
	if err != nil {
		clusterError(w, r, err)
		return
	}
	out := []BoxConfig{}
	for _, x := range all {
		if x.Box != b.Name {
			continue
		}
		c := BoxConfig{Name: x.Name, Keys: append([]string{}, x.Keys...), Synced: x.Source != "", Version: x.Version, UpdatedAt: x.UpdatedAt, Workloads: []string{}}
		for _, wl := range b.Workloads {
			if slices.Contains(wl.Configs, x.Name) {
				c.Workloads = append(c.Workloads, wl.Name)
			}
		}
		out = append(out, c)
	}
	slices.SortFunc(out, func(a, b BoxConfig) int { return strings.Compare(a.Name, b.Name) })
	writeJSON(w, http.StatusOK, out)
}

// config finds the Box, and the name of a Config that may not exist.
func (s *server) config(w http.ResponseWriter, r *http.Request, u auth.User) (*sdk.Box, string) {
	b := s.box(w, r, u)
	if b == nil {
		return nil, ""
	}
	name := r.PathValue("config")
	if !auth.ValidBox(name) { // Kontiner has one rule for all names
		writeError(w, http.StatusBadRequest, "invalid", "The name of a Config has only lowercase letters, digits, and -.")
		return nil, ""
	}
	return b, name
}

// RevealedKey is the value of one key, at this version of the Config.
type RevealedKey struct {
	Value   string `json:"value"`
	Version string `json:"version"`
}

// revealKey answers with one value of a Config, as reveal does for a variable.
func (s *server) revealKey(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, name := s.config(w, r, u)
	if b == nil {
		return
	}
	var req RevealRequest
	if !decode(w, r, &req) {
		return
	}
	if !configKey.MatchString(req.Name) {
		writeError(w, http.StatusBadRequest, "invalid", "Give the name of a key.")
		return
	}
	record := func(result string) {
		s.Log.Add(r.Context(), audit.Entry{At: time.Now(), User: u.Name, Action: "show config", Target: b.Name + "/" + name, Result: result, Source: address(r)})
	}
	if b.Name == portalBox && !u.Role.AtLeast(auth.Admin) {
		record("refused: " + req.Name + ": the portal's own Box")
		writeError(w, http.StatusForbidden, "forbidden", "Only an admin may see values of the portal's own Box.")
		return
	}
	cfg, err := s.Cluster.GetConfig(r.Context(), b.Name, name)
	if err != nil && !errors.Is(err, sdk.ErrNotFound) {
		clusterError(w, r, err)
		return
	}
	value, ok := "", false
	if err == nil {
		value, ok = cfg.Data[req.Name]
	}
	if !ok {
		writeError(w, http.StatusNotFound, "no_key", "This Config no longer has this key.")
		return
	}
	record("shown: " + req.Name)
	writeJSON(w, http.StatusOK, RevealedKey{value, cfg.Version})
}

// ConfigRequest is the body of POST /api/boxes/{box}/configs/{config}: what
// changes. The other keys stay as they are.
type ConfigRequest struct {
	Set    map[string]string `json:"set"`
	Remove []string          `json:"remove"`
	// Version is the Config's when the user decided, or "" to make a new one.
	// At any other, nothing is changed.
	Version string `json:"version"`
}

// check says what is wrong with the request itself, without a value in it.
func (req ConfigRequest) check() string {
	if len(req.Set)+len(req.Remove) == 0 {
		return "Nothing changes."
	}
	for _, key := range slices.Concat(slices.Collect(maps.Keys(req.Set)), req.Remove) {
		if !configKey.MatchString(key) {
			return "The name of a key has only letters, digits, _, ., and -, does not start with . or -, and has at most 128 characters."
		}
	}
	for key, value := range req.Set {
		if strings.ContainsRune(value, 0) {
			return "The value of " + key + " has a NUL character."
		}
	}
	return ""
}

func (req ConfigRequest) summary() string {
	var parts []string
	if len(req.Set) > 0 {
		parts = append(parts, "set "+strings.Join(slices.Sorted(maps.Keys(req.Set)), ", "))
	}
	if len(req.Remove) > 0 {
		parts = append(parts, "removed "+strings.Join(slices.Sorted(slices.Values(req.Remove)), ", "))
	}
	text := strings.Join(parts, "; ")
	if req.Version == "" {
		text = "new Config, " + text
	}
	return text
}

// apply returns data with the changes, or what is wrong.
func (req ConfigRequest) apply(data map[string]string) (map[string]string, string) {
	out := maps.Clone(data)
	if out == nil {
		out = map[string]string{}
	}
	for _, key := range req.Remove {
		_, set := req.Set[key]
		if _, ok := out[key]; !ok || set {
			return nil, "A key to remove does not exist, or is given twice."
		}
		delete(out, key)
	}
	maps.Copy(out, req.Set)
	size := 0
	for key, value := range out {
		size += len(key) + len(value)
	}
	switch {
	case len(out) == 0:
		return nil, "A Config has at least one key. Delete the Config instead."
	case len(out) > maxConfigKeys:
		return nil, fmt.Sprintf("A Config can have at most %d keys.", maxConfigKeys)
	case size > maxConfigBytes:
		return nil, fmt.Sprintf("The keys and values together can have at most %d KiB.", maxConfigBytes>>10)
	case maps.Equal(out, data):
		return nil, "The Config has these values already."
	}
	return out, ""
}

var (
	errConfigChanged = &refusal{http.StatusConflict, "config_changed", "This Config has changed in the meantime, so nothing was saved. Look at it again.", "the Config had changed"}
	errConfigSynced  = &refusal{http.StatusForbidden, "synced", "This Config is synced from Vault. Change it there.", "synced from Vault"}
	errConfigInUse   = &refusal{http.StatusConflict, "in_use", "A workload uses this Config. Remove it from the manifest first.", "in use"}
)

// configAt returns the Config if the portal can change it at this version.
func (s *server) configAt(ctx context.Context, box, name, version string) (*sdk.BoxConfig, error) {
	cfg, err := s.Cluster.GetConfig(ctx, box, name)
	var down *sdk.TransportError
	switch {
	case errors.Is(err, sdk.ErrNotFound) && version == "":
		return &sdk.BoxConfig{Name: name}, nil
	case errors.Is(err, sdk.ErrNotFound):
		return nil, errConfigChanged
	case errors.As(err, &down):
		return nil, &refusal{http.StatusBadGateway, "cluster_unreachable", "The portal cannot connect to the Kontiner master. Nothing was changed.", "the master did not answer"}
	case err != nil:
		return nil, err
	case cfg.Source != "":
		return nil, errConfigSynced
	case cfg.Version == "":
		return nil, sdk.ErrIncompatible
	case cfg.Version != version:
		return nil, errConfigChanged
	}
	return cfg, nil
}

func (s *server) setConfig(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, name := s.config(w, r, u)
	if b == nil {
		return
	}
	var req ConfigRequest
	if !decode(w, r, &req) {
		return
	}
	if problem := req.check(); problem != "" {
		writeError(w, http.StatusBadRequest, "invalid", problem)
		return
	}
	s.change(w, r, u, b, b.Revision, "change config", b.Name+"/"+name, req.summary(), func(ctx context.Context) (*sdk.Result, error) {
		cfg, err := s.configAt(ctx, b.Name, name, req.Version)
		if err != nil {
			return nil, err
		}
		data, problem := req.apply(cfg.Data)
		if problem != "" {
			return nil, &refusal{http.StatusBadRequest, "invalid", problem, "not valid"}
		}
		done, err := s.Cluster.SetConfigAt(ctx, b.Name, name, req.Version, data)
		var api *sdk.APIError
		switch {
		case errors.As(err, &api) && api.Status >= 500:
			// It can have failed after saving, as it began the rollout.
			return nil, &sdk.TransportError{Err: withoutValues(err, "the Config was refused", slices.Collect(maps.Values(data)))}
		case errors.Is(err, sdk.ErrPrecondition):
			return nil, errConfigChanged
		case errors.Is(err, sdk.ErrConflict): // a plugin began to sync it
			return nil, errConfigSynced
		case err != nil:
			return nil, withoutValues(err, "the Config was refused", slices.Collect(maps.Values(data)))
		case done.Rollout != nil:
			return done.Rollout, nil
		case len(done.Workloads) > 0:
			return nil, &settled{"saved", "rolled out after the change in progress", true}
		}
		return nil, &settled{"saved", "no workload uses it", false}
	})
}

// ConfigVersion is the body of DELETE /api/boxes/{box}/configs/{config}.
type ConfigVersion struct {
	Version string `json:"version"` // as in ConfigRequest, but never ""
}

func (s *server) deleteConfig(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, name := s.config(w, r, u)
	if b == nil {
		return
	}
	var req ConfigVersion
	if !decode(w, r, &req) {
		return
	}
	if req.Version == "" {
		writeError(w, http.StatusBadRequest, "invalid", "Give the Config's version.")
		return
	}
	s.change(w, r, u, b, b.Revision, "delete config", b.Name+"/"+name, "the whole Config", func(ctx context.Context) (*sdk.Result, error) {
		if _, err := s.configAt(ctx, b.Name, name, req.Version); err != nil {
			return nil, err
		}
		err := s.Cluster.DeleteConfigAt(ctx, b.Name, name, req.Version)
		switch {
		case errors.Is(err, sdk.ErrPrecondition):
			return nil, errConfigChanged
		case errors.Is(err, sdk.ErrConflict):
			return nil, errConfigInUse
		case err != nil:
			return nil, err
		}
		return nil, &settled{"deleted", "no workload used it", false}
	})
}
