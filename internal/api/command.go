package api

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/auth"
)

// Kontiner's own limits on a command.
const (
	maxArgs     = 256
	maxArgBytes = 64 << 10
	maxSeconds  = 600
	// maxCommandBody: JSON can need more bytes than the arguments.
	maxCommandBody = 512 << 10
)

// CommandRequest is the body of POST /api/boxes/{box}/instances/{instance}/command.
type CommandRequest struct {
	Command []string `json:"command"` // the program and its arguments; no shell reads them
	Seconds int      `json:"seconds"` // until it is stopped
	// Password is the user's own, again: a command can read the instance's
	// Secrets and environment.
	Password string `json:"password"`
}

// check says what is wrong, without a word of the command.
func (req CommandRequest) check() string {
	size := 0
	for _, a := range req.Command {
		size += len(a)
	}
	switch {
	case len(req.Command) == 0 || req.Command[0] == "":
		return "Give a command."
	case len(req.Command) > maxArgs || size > maxArgBytes:
		return fmt.Sprintf("A command can have at most %d arguments, and %d KiB in all.", maxArgs, maxArgBytes>>10)
	case slices.ContainsFunc(req.Command, func(a string) bool { return strings.ContainsRune(a, 0) }):
		return "The command has a NUL character."
	case req.Seconds < 1 || req.Seconds > maxSeconds:
		return fmt.Sprintf("Give a time limit from 1 to %d seconds.", maxSeconds)
	}
	return ""
}

// program is what the activity log shows of a command. An argument can be a
// password, and so can the value in NAME=value or in a command line that was
// given as one argument.
func (req CommandRequest) program() string {
	name := req.Command[0]
	if i := strings.IndexFunc(name, func(r rune) bool { return r == '=' || unicode.IsSpace(r) }); i >= 0 {
		name = name[:i]
	}
	if len(name) > 100 {
		name = name[:100]
	}
	return fmt.Sprintf("%q", name)
}

// CommandResult is how a command ended.
type CommandResult struct {
	ExitCode  int    `json:"exitCode"`
	Stdout    string `json:"stdout"`
	Stderr    string `json:"stderr"`
	Truncated bool   `json:"truncated"` // Kontiner left some output out
	TimedOut  bool   `json:"timedOut"`
}

// ofPlugin reports whether the instance is a plugin's agent, or in the Box of
// a plugin.
func ofPlugin(b *sdk.Box, in *sdk.Instance) bool {
	return pluginBox(b.Name) || slices.ContainsFunc(b.Workloads, func(wl sdk.Workload) bool { return wl.Name == in.Workload && wl.Plugin != "" })
}

func (s *server) runCommand(w http.ResponseWriter, r *http.Request, u auth.User) {
	b, in := s.instance(w, r, u)
	if in == nil {
		return
	}
	var req CommandRequest
	if !decode(w, r, &req) {
		return
	}
	if problem := req.check(); problem != "" {
		writeError(w, http.StatusBadRequest, "invalid", problem)
		return
	}
	program := req.program()
	record := func(result string) {
		s.Log.Add(r.Context(), audit.Entry{At: time.Now(), User: u.Name, Action: "run command", Target: b.Name + "/" + in.ID, Result: result, Source: address(r)})
	}
	no, err := s.mayRun(r, u, b, in, req.Password)
	if err != nil {
		sessionError(w, r, err)
		return
	}
	if no != nil {
		record("refused: " + program + ": " + no.why)
		writeError(w, no.status, no.code, no.message)
		return
	}

	// The server's own time limit is for quick answers.
	limit := time.Duration(req.Seconds) * time.Second
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(limit + 2*time.Minute)); err != nil {
		sessionError(w, r, err)
		return
	}
	record("started: " + program)
	// Also when the browser goes away: the command goes on, and the log says
	// how it ended.
	var res *sdk.ExecResult
	w = keepAlive(w, func() {
		res, err = s.Cluster.Exec(context.WithoutCancel(r.Context()), in.ID, req.Command, sdk.ExecOptions{Timeout: limit})
	})
	if err != nil {
		what, no := notRun(r, err)
		record(what + ": " + program + ": " + no.why)
		writeError(w, no.status, no.code, no.message)
		return
	}
	result := fmt.Sprintf("ended: %s: exit code %d", program, res.ExitCode)
	if res.TimedOut {
		result = fmt.Sprintf("stopped after %d s: %s", req.Seconds, program)
	}
	record(result)
	writeJSON(w, http.StatusOK, CommandResult{ExitCode: res.ExitCode, Stdout: string(res.Stdout), Stderr: string(res.Stderr), Truncated: res.Truncated, TimedOut: res.TimedOut})
}

// mayRun says why u may not run anything in the instance, or nil. The route
// has checked the role.
func (s *server) mayRun(r *http.Request, u auth.User, b *sdk.Box, in *sdk.Instance, password string) (*refusal, error) {
	if ofPlugin(b, in) {
		return &refusal{http.StatusForbidden, "plugin_managed", "A plugin manages this instance, so no command can run in it from here.", "managed by a plugin"}, nil
	}
	err := s.Auth.CheckPassword(r.Context(), u, password, address(r))
	if errors.Is(err, auth.ErrSignIn) {
		// 403, as in changePassword.
		return &refusal{http.StatusForbidden, "wrong_password", "The password is wrong.", "wrong password"}, nil
	}
	return nil, err
}

// notRun explains an error of the master about a command, and says for the
// activity log whether the command was refused, failed, or may have run.
func notRun(r *http.Request, err error) (what string, no *refusal) {
	var down *sdk.TransportError
	var api *sdk.APIError
	switch {
	case errors.Is(err, sdk.ErrNotFound):
		return "refused", &refusal{http.StatusNotFound, "no_instance", "This instance no longer exists. It may have been replaced.", "no such instance"}
	case errors.Is(err, sdk.ErrIncompatible):
		return "refused", &refusal{http.StatusBadGateway, "cluster_too_old", "Kontiner on the node of this instance is too old to run commands. Upgrade it first.", "Kontiner is too old"}
	case errors.Is(err, sdk.ErrInvalid):
		return "refused", &refusal{http.StatusBadRequest, "invalid", "The master refused this command.", "not valid"}
	case errors.Is(err, sdk.ErrConflict) && errors.As(err, &api):
		// The words can quote the command, so only the user gets them.
		return "refused", &refusal{http.StatusConflict, "not_run", "The command could not run: " + api.Message, "it could not run"}
	case errors.As(err, &api) && api.Status == http.StatusServiceUnavailable && strings.Contains(api.Message, "too many exec sessions"):
		return "refused", &refusal{http.StatusBadGateway, "too_many_terminals", "Too many terminals are open in the cluster. Close one, or try again later.", "too many terminals"}
	case errors.As(err, &api) && api.Status == http.StatusServiceUnavailable:
		return "refused", &refusal{http.StatusBadGateway, "node_down", "The node of this instance does not answer, so the command did not run.", "the node did not answer"}
	case errors.As(err, &down), errors.As(err, &api) && api.Status > http.StatusInternalServerError:
		log.Printf("portal: %s %s: no answer about a command", r.Method, r.URL.Path)
		return "unknown", &refusal{http.StatusBadGateway, "result_unknown", "There was no answer. The command may have run: check before you try again.", "no answer"}
	}
	log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
	return "failed", &refusal{http.StatusBadGateway, "cluster_error", "The Kontiner master answered with an error. The portal's log has the details.", "the master answered with an error"}
}

// aliveEvery is how often a long answer shows that it is still coming.
var aliveEvery = time.Minute

// keepAlive waits for do. When that takes long it begins the answer with empty
// lines, which JSON allows, because a browser gives up on one that sends
// nothing for some minutes. The status is then 200, also when the answer that
// follows is an error.
func keepAlive(w http.ResponseWriter, do func()) http.ResponseWriter {
	done := make(chan struct{})
	go func() {
		defer close(done)
		do()
	}()
	tick := time.NewTicker(aliveEvery)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return w
		case <-tick.C:
			if _, begun := w.(begunAnswer); !begun {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("Cache-Control", "no-store")
				w = begunAnswer{w}
			}
			_, _ = w.Write([]byte("\n"))
			_ = http.NewResponseController(w).Flush()
		}
	}
}

// begunAnswer has sent its status already.
type begunAnswer struct{ http.ResponseWriter }

func (begunAnswer) WriteHeader(int) {}

func (b begunAnswer) Unwrap() http.ResponseWriter { return b.ResponseWriter }
