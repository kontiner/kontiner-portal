package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/auth"
)

// Kontiner's own limits on the environment of a workload.
const (
	maxEnv      = 128
	maxEnvBytes = 64 << 10 // names and values together
	maxEnvName  = 256
)

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Environment has the names of a workload's variables and never a value: a
// value can be a password. Those from Configs and Secrets are not in it.
type Environment struct {
	Revision int64    `json:"revision"` // the Box's
	Names    []string `json:"names"`
}

func (s *server) getEnvironment(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, wl := s.workload(w, r, u)
	if wl == nil {
		return
	}
	out := Environment{Revision: b.Revision, Names: make([]string, 0, len(wl.Env))}
	for _, e := range wl.Env {
		out.Names = append(out.Names, e.Name)
	}
	writeJSON(w, http.StatusOK, out)
}

// RevealRequest is the body of POST .../environment/reveal.
type RevealRequest struct {
	Name string `json:"name"`
}

// Revealed is the value of one variable.
type Revealed struct {
	Value string `json:"value"`
}

// reveal answers with the value of one variable. The activity log says who
// saw which one, not the value.
func (s *server) reveal(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, wl := s.workload(w, r, u)
	if wl == nil {
		return
	}
	var req RevealRequest
	if !decode(w, r, &req) {
		return
	}
	if !validEnvName(req.Name) {
		writeError(w, http.StatusBadRequest, "invalid", "Give the name of a variable.")
		return
	}
	record := func(result string) {
		s.Log.Add(r.Context(), audit.Entry{At: time.Now(), User: u.Name, Action: "show environment", Target: b.Name + "/" + wl.Name, Result: result, Source: address(r)})
	}
	if b.Name == portalBox && !u.Role.AtLeast(auth.Admin) {
		record("refused: " + req.Name + ": the portal's own Box")
		writeError(w, http.StatusForbidden, "forbidden", "Only an admin may see values of the portal's own Box.")
		return
	}
	i := slices.IndexFunc(wl.Env, func(e sdk.EnvVar) bool { return e.Name == req.Name })
	if i < 0 {
		writeError(w, http.StatusNotFound, "no_variable", "This workload no longer has this variable.")
		return
	}
	record("shown: " + req.Name)
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, Revealed{wl.Env[i].Value})
}

// EnvironmentRequest is the body of POST .../environment: what changes. The
// other variables stay as they are, so the browser does not need their values.
type EnvironmentRequest struct {
	Set      map[string]string `json:"set"`
	Remove   []string          `json:"remove"`
	Revision int64             `json:"revision"` // as in ScaleRequest
}

func validEnvName(name string) bool { return len(name) <= maxEnvName && envName.MatchString(name) }

// apply returns env with the changes, and the names of what it adds, changes,
// and removes; or what is wrong, without a value in it.
func (req EnvironmentRequest) apply(env []sdk.EnvVar) (out []sdk.EnvVar, summary, problem string) {
	if len(req.Set)+len(req.Remove) == 0 {
		return nil, "", "Nothing changes."
	}
	var added, changed []string
	removed := slices.Sorted(slices.Values(req.Remove))
	left := map[string]string{}
	for name, value := range req.Set {
		if !validEnvName(name) {
			return nil, "", "The name of a variable has only letters, digits, and _, and does not start with a digit."
		}
		if strings.ContainsRune(value, 0) {
			return nil, "", "The value of " + name + " has a NUL character."
		}
		left[name] = value
	}
	for i, name := range removed {
		if _, set := req.Set[name]; set || i > 0 && removed[i-1] == name || !slices.ContainsFunc(env, func(e sdk.EnvVar) bool { return e.Name == name }) {
			return nil, "", "A variable to remove does not exist, or is given twice."
		}
	}
	for _, e := range env { // in their order
		if slices.Contains(removed, e.Name) {
			continue
		}
		if value, ok := left[e.Name]; ok {
			e.Value = value
			changed = append(changed, e.Name)
			delete(left, e.Name)
		}
		out = append(out, e)
	}
	for name, value := range left {
		added = append(added, name)
		out = append(out, sdk.EnvVar{Name: name, Value: value})
	}
	slices.Sort(added)
	slices.Sort(changed)
	slices.SortStableFunc(out[len(out)-len(added):], func(a, b sdk.EnvVar) int { return strings.Compare(a.Name, b.Name) })
	size := 0
	for _, e := range out {
		size += len(e.Name) + len(e.Value)
	}
	if len(out) > maxEnv {
		return nil, "", fmt.Sprintf("A workload can have at most %d variables.", maxEnv)
	}
	if size > maxEnvBytes {
		return nil, "", fmt.Sprintf("The names and values together can have at most %d KiB.", maxEnvBytes>>10)
	}
	var parts []string
	for _, p := range []struct {
		what  string
		names []string
	}{{"added", added}, {"changed", changed}, {"removed", removed}} {
		if len(p.names) > 0 {
			parts = append(parts, p.what+" "+strings.Join(p.names, ", "))
		}
	}
	return out, strings.Join(parts, "; "), ""
}

func (s *server) setEnvironment(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, wl := s.workload(w, r, u)
	if wl == nil {
		return
	}
	var req EnvironmentRequest
	if !decode(w, r, &req) {
		return
	}
	if req.Revision < 1 {
		writeError(w, http.StatusBadRequest, "invalid", "Give the Box's revision.")
		return
	}
	env, summary, problem := req.apply(wl.Env)
	if problem != "" && req.Revision == b.Revision { // else the Box has changed, which change answers
		writeError(w, http.StatusBadRequest, "invalid", problem)
		return
	}
	if summary == "" {
		summary = "environment"
	}
	// Without variables env is nil, which removes the field.
	s.change(w, r, u, b, req.Revision, "change environment", b.Name+"/"+wl.Name, summary, func(ctx context.Context) (*sdk.Result, error) {
		if wl.Plugin != "" {
			return nil, errPlugin
		}
		res, err := s.Cluster.PatchWorkload(ctx, b.Name, wl.Name, map[string]any{"env": env}, sdk.PatchOptions{IfRevision: req.Revision})
		values := make([]string, 0, len(env))
		for _, e := range env {
			values = append(values, e.Value)
		}
		return res, withoutValues(err, "the environment was refused", values)
	})
}

// withoutValues keeps values out of the master's words, which go to
// the user and to the portal's log. Kontiner writes only names today.
func withoutValues(err error, instead string, values []string) error {
	var api *sdk.APIError
	if !errors.As(err, &api) {
		return err
	}
	text := api.Message + "\n" + strings.Join(api.Problems, "\n")
	if strings.Contains(text, agentOfPlugin) { // change only looks for this; a value such as "1" can be in it
		return err
	}
	if !slices.ContainsFunc(values, func(v string) bool { return v != "" && strings.Contains(text, v) }) {
		return err
	}
	clean := *api
	clean.Message, clean.Problems = instead, nil
	return &clean
}
