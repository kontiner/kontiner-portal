package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/savana-id/kontiner/sdk"

	"github.com/savana-id/kontiner-portal/internal/audit"
	"github.com/savana-id/kontiner-portal/internal/auth"
)

const (
	maxTerminalMessage = 64 << 10
	maxInputWaiting    = 64 // messages that the command has not read
	// maxUnseen is how much output may be on its way to the browser. Without
	// a limit, a command that prints without end fills the browser's memory.
	maxUnseen = 256 << 10
	maxCells  = 1000 // columns or rows
)

type terminalLimits struct {
	start time.Duration // for the first message
	check time.Duration // between two looks at the user's session
	ping  time.Duration // between two looks at the browser
	idle  time.Duration // without input or output, as in Kontiner
}

// A variable, so that tests need not wait as long.
var terminalTimes = terminalLimits{30 * time.Second, 2 * time.Second, 30 * time.Second, 30 * time.Minute}

// The terminal's messages. Binary ones are input and output. Text ones from
// the browser are first a TerminalRequest and then TerminalNews; from the
// server they are TerminalState.
type (
	TerminalRequest struct {
		Command  []string `json:"command"`
		Password string   `json:"password"` // as in CommandRequest
		Cols     uint16   `json:"cols"`
		Rows     uint16   `json:"rows"`
	}
	TerminalNews struct {
		Cols uint16 `json:"cols,omitempty"` // a new size
		Rows uint16 `json:"rows,omitempty"`
		Seen int64  `json:"seen,omitempty"` // bytes of output shown since the last such message
	}
	TerminalState struct {
		Open     bool   `json:"open"`               // the command runs
		ExitCode *int   `json:"exitCode,omitempty"` // it ended by itself
		Code     string `json:"code,omitempty"`     // as in ErrorBody
		Message  string `json:"message,omitempty"`
	}
)

// ownPage reports whether a page of the portal itself sent the request.
// Browsers let any website open a WebSocket, and send the cookies with it
// from other ports of the same host.
func ownPage(r *http.Request) bool {
	origin, err := url.Parse(r.Header.Get("Origin"))
	return err == nil && origin.Host != "" && strings.EqualFold(origin.Host, r.Host)
}

var (
	errLeft      = errors.New("the browser left")
	errSignedOut = errors.New("signed out")
	errIdle      = errors.New("idle")
	errNotRead   = errors.New("the command does not read its input")
)

func (s *server) terminal(w http.ResponseWriter, r *http.Request, u auth.User) {
	if !ownPage(r) {
		writeError(w, http.StatusForbidden, "other_website", "The request comes from another website.")
		return
	}
	times := terminalTimes
	b, in := s.instance(w, r, u)
	if in == nil {
		return
	}
	conn, err := websocket.Accept(w, r, nil)
	if err != nil {
		return // it has answered
	}
	defer conn.CloseNow()
	conn.SetReadLimit(maxTerminalMessage)
	// The connection outlives the session, to say why that ended. A canceled
	// read or write closes it.
	live, hangUp := context.WithCancel(r.Context())
	defer hangUp()
	say := func(state TerminalState) {
		ctx, cancel := context.WithTimeout(live, 5*time.Second)
		defer cancel()
		raw, _ := json.Marshal(state)
		if conn.Write(ctx, websocket.MessageText, raw) == nil && !state.Open {
			_ = conn.Close(websocket.StatusNormalClosure, "")
		}
	}

	var req TerminalRequest
	first, cancel := context.WithTimeout(live, times.start)
	kind, raw, err := conn.Read(first)
	cancel()
	if err != nil {
		return
	}
	if kind != websocket.MessageText || json.Unmarshal(raw, &req) != nil {
		say(TerminalState{Code: "invalid", Message: "The request is not valid."})
		return
	}
	command := CommandRequest{Command: req.Command, Seconds: 1}
	if problem := command.check(); problem != "" {
		say(TerminalState{Code: "invalid", Message: problem})
		return
	}
	if req.Cols < 1 || req.Rows < 1 || req.Cols > maxCells || req.Rows > maxCells {
		say(TerminalState{Code: "invalid", Message: "Give the size of the terminal."})
		return
	}
	program := command.program()
	record := func(result string) {
		s.Log.Add(r.Context(), audit.Entry{At: time.Now(), User: u.Name, Action: "terminal", Target: b.Name + "/" + in.ID, Result: result, Source: address(r)})
	}
	no, err := s.mayRun(r, u, b, in, req.Password)
	if early := (auth.ErrTooEarly{}); errors.As(err, &early) {
		say(TerminalState{Code: "too_many_attempts", Message: tooEarly(early)})
		return
	} else if err != nil {
		log.Printf("portal: %s %s: %v", r.Method, r.URL.Path, err)
		say(TerminalState{Code: "internal", Message: "Something went wrong. The portal's log has the details."})
		return
	}
	if no != nil {
		record("refused: " + program + ": " + no.why)
		say(TerminalState{Code: no.code, Message: no.message})
		return
	}

	ctx, stop := context.WithCancelCause(live)
	defer stop(nil)
	t := &terminal{conn: conn, live: live, ctx: ctx, stop: stop, input: make(chan func(*sdk.Session) error, maxInputWaiting), seen: make(chan struct{}, 1)}
	t.active()
	// A browser that no longer takes anything must not hold up the end.
	defer context.AfterFunc(ctx, func() { time.AfterFunc(5*time.Second, hangUp) })()
	go t.read()
	go t.watch(times, func() error { return s.stillAdmin(ctx, u) })

	record("started: " + program)
	begun := time.Now()
	end := func(why string) {
		record(fmt.Sprintf("ended after %s: %s: %s", time.Since(begun).Round(time.Second), program, why))
	}
	session, err := s.Cluster.StartSession(ctx, in.ID, req.Command, sdk.SessionOptions{Stdin: true, TTY: true, Cols: req.Cols, Rows: req.Rows, Term: "xterm-256color", Stdout: t})
	exit := 0
	if err == nil {
		say(TerminalState{Open: true})
		go t.write(session)
		exit, err = session.Wait()
	} else if ctx.Err() == nil {
		what, no := notRun(r, err)
		record(what + ": " + program + ": " + no.why)
		say(TerminalState{Code: no.code, Message: no.message})
		return
	}
	switch cause := context.Cause(ctx); {
	case errors.Is(cause, errSignedOut):
		end("signed out, or no longer an admin")
		say(TerminalState{Code: "signed_out", Message: "The terminal is closed: your session has ended, or your role has changed."})
	case errors.Is(cause, errIdle):
		end("nothing happened for " + times.idle.String())
		say(TerminalState{Code: "idle", Message: fmt.Sprintf("The terminal is closed: nothing happened in it for %d minutes.", int(times.idle.Minutes()))})
	case errors.Is(cause, errNotRead):
		end(cause.Error())
		say(TerminalState{Code: "not_read", Message: "The terminal is closed: the command did not read its input."})
	case ctx.Err() != nil:
		end(errLeft.Error())
	case err != nil:
		end("it could not run, or the connection to it broke")
		message := "The connection to the command broke."
		if down := (*sdk.TransportError)(nil); !errors.As(err, &down) {
			message = "The command ended: " + err.Error() // it can quote the command, so only the user gets it
		}
		say(TerminalState{Code: "broken", Message: message})
	default:
		end(fmt.Sprintf("exit code %d", exit))
		say(TerminalState{ExitCode: &exit})
	}
}

// stillAdmin fails when the user has signed out, or may no longer do this.
func (s *server) stillAdmin(ctx context.Context, u auth.User) error {
	now, err := s.Auth.Current(ctx, u)
	if err == nil && !now.Role.AtLeast(auth.Admin) {
		return auth.ErrNoSession
	}
	return err
}

// terminal connects a browser with a session until ctx ends.
type terminal struct {
	conn  *websocket.Conn
	live  context.Context // the connection's
	ctx   context.Context // the session's
	stop  context.CancelCauseFunc
	input chan func(*sdk.Session) error
	last  atomic.Int64 // when there was input or output

	mu     sync.Mutex
	unseen int64
	seen   chan struct{} // has one when unseen became less
}

func (t *terminal) active() { t.last.Store(time.Now().UnixNano()) }

// Write sends output to the browser. It waits while too much is on its way.
func (t *terminal) Write(p []byte) (int, error) {
	t.active()
	for {
		t.mu.Lock()
		if t.unseen < maxUnseen {
			t.unseen += int64(len(p))
			t.mu.Unlock()
			break
		}
		t.mu.Unlock()
		select {
		case <-t.seen:
		case <-t.ctx.Done():
			return 0, context.Cause(t.ctx)
		}
	}
	if err := t.conn.Write(t.live, websocket.MessageBinary, p); err != nil {
		t.stop(errLeft)
		return 0, err
	}
	return len(p), nil
}

// read takes what the browser sends. It never waits for the command, because
// it also has to notice that the browser left.
func (t *terminal) read() {
	for {
		kind, p, err := t.conn.Read(t.live)
		if err != nil {
			t.stop(errLeft)
			return
		}
		var do func(*sdk.Session) error
		if kind == websocket.MessageBinary {
			t.active()
			do = func(s *sdk.Session) error { _, err := s.Write(p); return err }
		} else {
			var n TerminalNews
			if json.Unmarshal(p, &n) != nil || n.Seen < 0 || n.Cols > maxCells || n.Rows > maxCells {
				t.stop(errLeft)
				return
			}
			if n.Seen > 0 {
				t.mu.Lock()
				t.unseen = max(0, t.unseen-n.Seen)
				t.mu.Unlock()
				select {
				case t.seen <- struct{}{}:
				default:
				}
			}
			if n.Cols == 0 || n.Rows == 0 {
				continue
			}
			do = func(s *sdk.Session) error { return s.Resize(n.Cols, n.Rows) }
		}
		select {
		case t.input <- do:
		default:
			t.stop(errNotRead)
			return
		}
	}
}

// write passes the input on.
func (t *terminal) write(s *sdk.Session) {
	for {
		select {
		case do := <-t.input:
			if do(s) != nil {
				return // the session has ended
			}
		case <-t.ctx.Done():
			return
		}
	}
}

// watch ends the session when the user may no longer have it, nothing
// happens, or the browser is gone without a word.
func (t *terminal) watch(times terminalLimits, allowed func() error) {
	check, ping := time.NewTicker(times.check), time.NewTicker(times.ping)
	defer check.Stop()
	defer ping.Stop()
	for {
		select {
		case <-t.ctx.Done():
			return
		case <-check.C:
			if err := allowed(); err != nil {
				if !errors.Is(err, auth.ErrNoSession) && t.ctx.Err() == nil {
					log.Printf("portal: terminal: check of the session: %v", err)
				}
				t.stop(errSignedOut)
				return
			}
			if time.Since(time.Unix(0, t.last.Load())) >= times.idle {
				t.stop(errIdle)
				return
			}
		case <-ping.C:
			go func() {
				ctx, cancel := context.WithTimeout(t.live, times.ping)
				defer cancel()
				if t.conn.Ping(ctx) != nil {
					t.stop(errLeft)
				}
			}()
		}
	}
}

var _ io.Writer = (*terminal)(nil)
