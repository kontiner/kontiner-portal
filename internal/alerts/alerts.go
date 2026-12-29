// Package alerts tells admins about problems of the cluster: one message when
// a problem starts, and one when it ends.
package alerts

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

// The kinds of alerts.
const (
	NodeSilent     = "node_silent"
	NodeDisk       = "node_disk"
	Certificate    = "certificate"
	WorkloadReady  = "workload_ready"
	WorkloadMemory = "workload_memory"
	RolloutFailed  = "rollout_failed"
	WorkloadOOM    = "workload_oom"
)

const (
	// settle is how long no alert starts after the portal starts or the master
	// could not be read: the nodes need a moment to report to it again.
	settle = time.Minute
	// margin is how many points the disk must fall below the limit before the
	// alert ends, so that a disk at the limit does not send one message after
	// another.
	margin = 2
	// giveUp is how long an undelivered message is tried.
	giveUp = 24 * time.Hour
)

// Alert is a problem that goes on now.
type Alert struct {
	ID        string    `json:"id"`
	Kind      string    `json:"kind"`
	Target    string    `json:"target"` // NODE, BOX, BOX/WORKLOAD, or portal
	Detail    string    `json:"detail"`
	StartedAt time.Time `json:"startedAt"`
}

// Message is what a channel delivers, and the body of the webhook.
type Message struct {
	// ID is the same when a message is sent again, and differs between the
	// start and the end of an alert.
	ID        string    `json:"id"`
	Event     string    `json:"event"` // started, ended, or test
	Kind      string    `json:"kind"`
	Target    string    `json:"target"`
	Detail    string    `json:"detail"`
	StartedAt time.Time `json:"startedAt"`
	At        time.Time `json:"at"`
}

// Cluster is what the alerts need from the master. *sdk.Client implements it.
type Cluster interface {
	ListInstances(ctx context.Context) ([]sdk.Instance, error)
	ListWorkloads(ctx context.Context) ([]sdk.WorkloadSummary, error)
	ListBoxes(ctx context.Context) ([]sdk.BoxSummary, error)
	OperationResult(ctx context.Context, id string) (*sdk.Result, error)
	Logs(ctx context.Context, o sdk.LogOptions) (*sdk.Logs, error)
	ListNodes(ctx context.Context) ([]sdk.Node, error)
}

// Service checks the cluster and delivers messages.
type Service struct {
	db      *sql.DB
	cluster Cluster
	expires time.Time // of the portal's certificate
	now     func() time.Time
	send    map[string]func(context.Context, Settings, Message) error // by channel

	// Only Check uses these.
	settled time.Time            // no alert about the cluster starts before this
	short   map[string]time.Time // since when a workload has too few ready instances
	kills   map[string]time.Time // when a kill of a workload was last seen
	logs    map[string]string    // killNote by instance
	ooms    map[string]string    // the instance of the last kill that the master listed, by workload

	mu       sync.Mutex
	delivery map[string]*delivery // by channel
}

type delivery struct {
	problem string
	pause   time.Duration
	next    time.Time
}

// New returns a Service that does nothing until Run. expires is when the
// portal's certificate does.
func New(db *sql.DB, cluster Cluster, expires time.Time) *Service {
	s := &Service{db: db, cluster: cluster, expires: expires, now: time.Now, delivery: map[string]*delivery{},
		kills: map[string]time.Time{}, logs: map[string]string{}, ooms: map[string]string{},
		send: map[string]func(context.Context, Settings, Message) error{Email: sendEmail, Webhook: sendWebhook}}
	s.settled = s.now().Add(settle)
	return s
}

// Run checks and delivers until ctx ends. They run apart, so that a mail server
// that hangs does not hold up the checks.
func (s *Service) Run(ctx context.Context) {
	go every(ctx, 5*time.Second, s.Deliver)
	every(ctx, 15*time.Second, s.Check)
}

func every(ctx context.Context, pause time.Duration, do func(context.Context) error) {
	for {
		if err := do(ctx); err != nil && ctx.Err() == nil {
			log.Printf("portal: alerts: %v", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(pause):
		}
	}
}

// finding is what a check says about one kind of problem of one target. What is
// not known has no finding, and changes nothing.
type finding struct {
	bad    bool // a new alert starts
	over   bool // an alert that goes on ends
	detail string
}

type key struct{ kind, target string }

// Check looks at the cluster once.
func (s *Service) Check(ctx context.Context) error {
	set, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	st, down := s.look(ctx)
	now := s.now()
	if down != nil {
		// The pages show that the master is down. It says nothing about the rest.
		s.settled = now.Add(settle)
		s.short = nil // nobody saw whether it went on
	}
	active, err := s.Active(ctx)
	if err != nil {
		return err
	}
	going := map[key]Alert{}
	for _, a := range active {
		going[key{a.Kind, a.Target}] = a
	}
	found := s.certificate(set, now)
	if found == nil {
		found = map[key]finding{}
	}
	if down == nil {
		maps.Copy(found, nodes(st.nodes, set, now))
		maps.Copy(found, s.ready(st, set, now))
		maps.Copy(found, memory(st, set))
		maps.Copy(found, s.rollouts(ctx, st, going))
		maps.Copy(found, s.outOfMemory(ctx, st, going, now))
	}
	for k, f := range found {
		a, on := going[k]
		switch {
		case !on && f.bad && (k.kind == Certificate || !now.Before(s.settled)):
			err = s.start(ctx, set, Alert{ID: rand.Text(), Kind: k.kind, Target: k.target, Detail: f.detail, StartedAt: now})
		case on && f.over:
			err = s.end(ctx, set, a, f.detail, now)
		}
		if err != nil {
			return err
		}
	}
	if down != nil {
		return nil
	}
	for _, a := range active {
		if gone := st.gone(a); gone != "" {
			if err := s.end(ctx, set, a, gone, now); err != nil {
				return err
			}
		}
	}
	return nil
}

// state is what the master says at one check.
type state struct {
	nodes     []sdk.Node
	instances []sdk.Instance
	workloads []sdk.WorkloadSummary
	boxes     []sdk.BoxSummary
}

func (s *Service) look(ctx context.Context) (st state, err error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if st.nodes, err = s.cluster.ListNodes(ctx); err != nil {
		return st, err
	}
	if st.instances, err = s.cluster.ListInstances(ctx); err != nil {
		return st, err
	}
	if st.workloads, err = s.cluster.ListWorkloads(ctx); err != nil {
		return st, err
	}
	if st.boxes, err = s.cluster.ListBoxes(ctx); err != nil {
		return st, err
	}
	return st, nil
}

// gone says that what an alert is about no longer exists, or "".
func (st state) gone(a Alert) string {
	switch a.Kind {
	case NodeSilent, NodeDisk:
		if !slices.ContainsFunc(st.nodes, func(n sdk.Node) bool { return n.Name == a.Target }) {
			return "The node is no longer in the cluster."
		}
	case WorkloadReady, WorkloadMemory, WorkloadOOM:
		if !slices.ContainsFunc(st.workloads, func(w sdk.WorkloadSummary) bool { return w.Box+"/"+w.Name == a.Target }) &&
			!slices.ContainsFunc(st.instances, func(in sdk.Instance) bool { return a.Kind == WorkloadOOM && in.Box+"/"+in.Workload == a.Target }) {
			return "It no longer exists."
		}
	case RolloutFailed:
		if !slices.ContainsFunc(st.boxes, func(b sdk.BoxSummary) bool { return b.Name == a.Target }) {
			return "The Box no longer exists."
		}
	}
	return ""
}

func nodes(nodes []sdk.Node, set Settings, now time.Time) map[key]finding {
	out := map[key]finding{}
	for _, n := range nodes {
		if n.LastHeartbeat.IsZero() {
			continue // it was registered, but never ran
		}
		silent := now.Sub(n.LastHeartbeat)
		f := finding{detail: "The node reports again."}
		if f.bad = silent > time.Duration(set.SilentMinutes)*time.Minute; f.bad {
			f.detail = fmt.Sprintf("The node has not reported since %s.", n.LastHeartbeat.UTC().Format("2006-01-02 15:04:05 UTC"))
		}
		f.over = !f.bad
		out[key{NodeSilent, n.Name}] = f

		// What a silent node said last about its disk may be wrong by now.
		if silent > sdk.HeartbeatGrace || n.Usage == nil || n.Usage.DiskBytes <= 0 {
			continue
		}
		used := 100 * float64(max(n.Usage.DiskBytes-n.FreeDiskBytes, 0)) / float64(n.Usage.DiskBytes)
		out[key{NodeDisk, n.Name}] = finding{
			bad:    used > float64(set.DiskPercent),
			over:   used <= float64(set.DiskPercent-margin),
			detail: fmt.Sprintf("The disk is %.1f%% full; the limit is %d%%.", used, set.DiskPercent),
		}
	}
	return out
}

func (s *Service) start(ctx context.Context, set Settings, a Alert) error {
	return s.change(ctx, set, Message{ID: a.ID + "-started", Event: "started", Kind: a.Kind, Target: a.Target, Detail: a.Detail, StartedAt: a.StartedAt, At: a.StartedAt},
		`INSERT INTO alerts (id, kind, target, detail, started_at) VALUES (?, ?, ?, ?, ?)`, a.ID, a.Kind, a.Target, a.Detail, a.StartedAt.Unix())
}

func (s *Service) end(ctx context.Context, set Settings, a Alert, detail string, now time.Time) error {
	return s.change(ctx, set, Message{ID: a.ID + "-ended", Event: "ended", Kind: a.Kind, Target: a.Target, Detail: detail, StartedAt: a.StartedAt, At: now},
		`DELETE FROM alerts WHERE id = ?`, a.ID)
}

// change stores a new state and its messages together, so that a restart
// neither loses nor repeats them.
func (s *Service) change(ctx context.Context, set Settings, m Message, query string, args ...any) error {
	m.StartedAt, m.At = m.StartedAt.UTC().Truncate(time.Second), m.At.UTC().Truncate(time.Second)
	body, err := json.Marshal(m)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, query, args...); err != nil {
		return err
	}
	for _, c := range set.channels() {
		if _, err := tx.ExecContext(ctx, `INSERT INTO messages (at, channel, message) VALUES (?, ?, ?)`, m.At.Unix(), c, string(body)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Active returns the problems that go on now, oldest first.
func (s *Service) Active(ctx context.Context) ([]Alert, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, kind, target, detail, started_at FROM alerts ORDER BY started_at, kind, target`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Alert{}
	for rows.Next() {
		var a Alert
		var at int64
		if err := rows.Scan(&a.ID, &a.Kind, &a.Target, &a.Detail, &at); err != nil {
			return nil, err
		}
		a.StartedAt = time.Unix(at, 0).UTC()
		out = append(out, a)
	}
	return out, rows.Err()
}

// Deliver sends the messages that wait, in order. A channel that fails is tried
// again after a pause, and does not hold up the other.
func (s *Service) Deliver(ctx context.Context) error {
	set, err := s.Settings(ctx)
	if err != nil {
		return err
	}
	on := map[string]bool{}
	for _, c := range set.channels() {
		on[c] = true
	}
	for _, c := range []string{Email, Webhook} {
		if !on[c] { // turned off: nobody waits for these
			if _, err := s.db.ExecContext(ctx, `DELETE FROM messages WHERE channel = ?`, c); err != nil {
				return err
			}
			s.result(c, nil)
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, len(on))
	for c := range on {
		wg.Go(func() { errs <- s.deliver(ctx, set, c) })
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			err = e
		}
	}
	return err
}

func (s *Service) deliver(ctx context.Context, set Settings, channel string) error {
	if s.waits(channel) {
		return nil
	}
	for {
		old := s.now().Add(-giveUp).Unix()
		if res, err := s.db.ExecContext(ctx, `DELETE FROM messages WHERE channel = ? AND at < ?`, channel, old); err != nil {
			return err
		} else if n, _ := res.RowsAffected(); n > 0 {
			log.Printf("portal: alerts: gave up on %d messages by %s after a day", n, channel)
		}
		var id int64
		var body []byte
		err := s.db.QueryRowContext(ctx, `SELECT id, message FROM messages WHERE channel = ? ORDER BY id LIMIT 1`, channel).Scan(&id, &body)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		var m Message
		if err := json.Unmarshal(body, &m); err != nil {
			return err
		}
		err = s.try(ctx, set, channel, m)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		s.result(channel, err)
		if err != nil {
			return fmt.Errorf("%s: %w", channel, err)
		}
		if _, err := s.db.ExecContext(context.WithoutCancel(ctx), `DELETE FROM messages WHERE id = ?`, id); err != nil {
			return err
		}
	}
}

func (s *Service) try(ctx context.Context, set Settings, channel string, m Message) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return s.send[channel](ctx, set, m)
}

func (s *Service) waits(channel string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	d := s.delivery[channel]
	return d != nil && s.now().Before(d.next)
}

// result notes how a delivery went. The pause doubles up to 15 minutes.
func (s *Service) result(channel string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		delete(s.delivery, channel)
		return
	}
	d := s.delivery[channel]
	if d == nil {
		d = &delivery{pause: 30 * time.Second}
		s.delivery[channel] = d
	}
	d.pause = min(2*d.pause, 15*time.Minute)
	d.problem, d.next = err.Error(), s.now().Add(d.pause)
}

// Problems says why each channel fails now.
func (s *Service) Problems() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]string{}
	for c, d := range s.delivery {
		out[c] = d.problem
	}
	return out
}

// Test sends a message by every channel that is set up, and returns what went
// wrong by channel.
func (s *Service) Test(ctx context.Context) (map[string]string, error) {
	set, err := s.Settings(ctx)
	if err != nil {
		return nil, err
	}
	now := s.now().UTC().Truncate(time.Second)
	out := map[string]string{}
	for _, c := range set.channels() {
		m := Message{ID: rand.Text(), Event: "test", Detail: "This is a test. Nothing is wrong.", StartedAt: now, At: now}
		out[c] = ""
		if err := s.try(ctx, set, c, m); err != nil {
			out[c] = err.Error()
		}
	}
	return out, nil
}
