// Package prometheus reads what a Box or a node used in the past from the
// Prometheus that kt setup monitoring installs. What is used now comes from the
// master.
package prometheus

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	timeout   = 15 * time.Second
	maxAnswer = 4 << 20
)

// Client asks for the usage of one Box or node at a time. The queries are
// made here, never from what a browser sends.
type Client struct {
	query  string // the URL of its range queries
	client *http.Client
}

// New returns a client for the Prometheus at address, http(s)://HOST[:PORT][/PATH].
func New(address string) (*Client, error) {
	u, err := url.Parse(address)
	// The address is not repeated in the error: it can hold a password.
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return nil, errors.New("the Prometheus address must be http://HOST:PORT or https://HOST:PORT, without a password")
	}
	return &Client{query: u.JoinPath("api/v1/query_range").String(), client: &http.Client{
		Timeout: timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("unexpected redirect")
		},
	}}, nil
}

// Resolution is the shortest time between two values. The master is scraped
// more often.
const Resolution = 30 * time.Second

// steps are those that a time axis reads well with.
var steps = []time.Duration{Resolution, time.Minute, 2 * time.Minute, 5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute,
	time.Hour, 2 * time.Hour, 6 * time.Hour, 24 * time.Hour}

// maxValues is about as many as a chart can show.
const maxValues = 180

// Range is a span of time with a value every Step, Start and End included.
type Range struct {
	Start, End time.Time
	Step       time.Duration
}

// Between returns the Range from about start to end, with a Step that suits
// it.
func Between(start, end time.Time) Range {
	end = end.UTC().Truncate(Resolution) // so that the values stay in place between two calls
	span := end.Sub(start)
	step := steps[len(steps)-1]
	for _, s := range steps {
		if span <= maxValues*s {
			step = s
			break
		}
	}
	return Range{Start: end.Add(-max(span, 0).Truncate(step)), End: end, Step: step}
}

// Averaged reports whether each value is the average of the Step before it,
// and not the use at one moment.
func (r Range) Averaged() bool { return r.Step > Resolution }

func (r Range) points() int { return int(r.End.Sub(r.Start)/r.Step) + 1 }

// Series is the use of all instances together at each time of a Range.
type Series struct {
	// Values has nil where the use is not known, and 0 where nothing ran.
	Values []*float64
	// Partial are the indexes of the values that some instances are missing
	// from.
	Partial []int
}

// Usage is what was used over a Range: cores of CPU, and bytes of memory and
// disk. What was not asked for has no Values.
type Usage struct{ CPU, Memory, Disk Series }

// Usage returns the CPU use in cores and the memory use in bytes of one
// workload of a Box, or of all of them when workload is empty. CronJob runs are
// left out.
func (p *Client) Usage(ctx context.Context, box, workload string, r Range) (Usage, error) {
	return p.ask(ctx, usageQuery(box, workload, r), r, "cpu", "memory")
}

// Peak returns the most CPU in cores and memory in bytes that one instance of a
// workload used in the 7 days before now, or nil for what is not known.
func (p *Client) Peak(ctx context.Context, box, workload string, now time.Time) (cpu, memory *float64, err error) {
	at := now.UTC().Truncate(Resolution)
	u, err := p.ask(ctx, peakQuery(box, workload), Range{Start: at, End: at, Step: Resolution}, "cpu", "memory")
	if err != nil {
		return nil, nil, err
	}
	return u.CPU.Values[0], u.Memory.Values[0], nil
}

// Instance returns the same of one instance of a Box, which can be of a CronJob.
// There is no value for the time that it did not run or did not report.
func (p *Client) Instance(ctx context.Context, box, id string, r Range) (Usage, error) {
	return p.ask(ctx, instanceQuery(box, id, r), r, "cpu", "memory")
}

// Node returns the same of a node's whole host, with what runs beside Kontiner,
// and the disk use of the filesystem of its worker's data directory.
// There is no value for the time that its worker did not report.
func (p *Client) Node(ctx context.Context, name string, r Range) (Usage, error) {
	return p.ask(ctx, nodeQuery(name, r), r, "cpu", "memory", "disk")
}

// Volume returns the disk use of the copy of a volume on one node. There is no
// value for the time that the copy was not there or was not measured.
func (p *Client) Volume(ctx context.Context, name, node string, r Range) (Usage, error) {
	return p.ask(ctx, volumeQuery(name, node, r), r, "disk")
}

// ask runs a query for the named series, told apart by the label what. "NAME
// missing" is where instances are missing from NAME, see usageQuery.
func (p *Client) ask(ctx context.Context, query string, r Range, names ...string) (u Usage, err error) {
	form := url.Values{"query": {query}, "start": {unix(r.Start)}, "end": {unix(r.End)},
		"step": {strconv.FormatFloat(r.Step.Seconds(), 'f', -1, 64)}, "timeout": {timeout.String()}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.query, strings.NewReader(form.Encode()))
	if err != nil {
		return u, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := p.client.Do(req)
	if err != nil {
		return u, err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if err != nil {
		return u, err
	}
	var a answer
	if err := json.Unmarshal(raw, &a); err != nil || a.Status != "success" || a.Data.Type != "matrix" {
		return u, fmt.Errorf("Prometheus answered with status %d: %.200q", res.StatusCode, a.Error)
	}
	all := map[string]*Series{"cpu": &u.CPU, "memory": &u.Memory, "disk": &u.Disk}
	for _, name := range names {
		all[name].Values = make([]*float64, r.points())
	}
	for _, s := range a.Data.Result {
		name, missing := strings.CutSuffix(s.Metric["what"], " missing")
		if !slices.Contains(names, name) {
			continue
		}
		to := all[name]
		for _, v := range s.Values {
			i := int(math.Round((v.at - float64(r.Start.Unix())) / r.Step.Seconds()))
			if i < 0 || i >= r.points() || math.IsNaN(v.value) || math.IsInf(v.value, 0) {
				continue
			}
			if missing {
				to.Partial = append(to.Partial, i)
			} else {
				to.Values[i] = &v.value
			}
		}
	}
	return u, nil
}

func unix(t time.Time) string { return strconv.FormatInt(t.Unix(), 10) }

type answer struct {
	Status string `json:"status"`
	Error  string `json:"error"`
	Data   struct {
		Type   string `json:"resultType"`
		Result []struct {
			Metric map[string]string `json:"metric"`
			Values []sample          `json:"values"`
		} `json:"result"`
	} `json:"data"`
}

// sample is [time, "value"].
type sample struct{ at, value float64 }

func (s *sample) UnmarshalJSON(b []byte) error {
	var value string
	if err := json.Unmarshal(b, &[]any{&s.at, &value}); err != nil {
		return err
	}
	var err error
	s.value, err = strconv.ParseFloat(value, 64)
	return err
}

// usageQuery asks for four series at once, told apart by the label what: the
// use of the CPU and of the memory, and how many running instances are
// missing from each.
func usageQuery(box, workload string, r Range) string {
	of := job + `,box=` + strconv.Quote(box)
	existed := `kontiner_box_revision{` + of + `,state="desired"}`
	if workload != "" {
		of += `,workload=` + strconv.Quote(workload)
		existed = `kontiner_workload_replicas{` + of + `,state="desired"}`
	}
	// The workloads that the Box had at the time, without its CronJobs.
	had := ` and on (workload) kontiner_workload_replicas{` + of + `,state="desired"}`
	reporting := reporting(of)
	running := `(kontiner_instance_info{` + of + `,phase=~"Running|Ready"}` + had + `)`
	var parts []string
	for _, m := range instanceMetrics {
		known := `max by (instance_id) (` + m.metric + `{` + of + `}` + had + ` and on (instance_id) ` + reporting + `)`
		// Nothing runs: 0, if the master was there to say so and
		// the Box or the workload existed.
		none := `(0 * max(` + existed + `) unless count(` + running + `))`
		parts = append(parts,
			label(over(r, "avg_over_time", `sum(`+known+`) or `+none), m.what),
			label(over(r, "max_over_time", `count(`+running+` unless on (instance_id) `+known+`)`), m.what+" missing"))
	}
	return strings.Join(parts, " or ")
}

// peakQuery reads every sample and not averages, which would hide a peak. What
// the master repeats of a silent worker was used too, so it needs no heartbeats.
func peakQuery(box, workload string) string {
	of := job + `,box=` + strconv.Quote(box) + `,workload=` + strconv.Quote(workload)
	var parts []string
	for _, m := range instanceMetrics {
		parts = append(parts, label(`max(max_over_time(`+m.metric+`{`+of+`}[7d]))`, m.what))
	}
	return strings.Join(parts, " or ")
}

func instanceQuery(box, id string, r Range) string {
	of := job + `,box=` + strconv.Quote(box) + `,instance_id=` + strconv.Quote(id)
	var parts []string
	for _, m := range instanceMetrics {
		parts = append(parts, label(over(r, "avg_over_time", `max(`+m.metric+`{`+of+`} and on (instance_id) `+reporting(of)+`)`), m.what))
	}
	return strings.Join(parts, " or ")
}

// nodeQuery needs no heartbeats: the master leaves out a worker that is silent.
func nodeQuery(name string, r Range) string {
	of := job + `,worker=` + strconv.Quote(name)
	return label(over(r, "avg_over_time", `max(kontiner_worker_host_cpu_used_cores{`+of+`})`), "cpu") + " or " +
		label(over(r, "avg_over_time", `max(kontiner_worker_host_memory_used_bytes{`+of+`})`), "memory") + " or " +
		// The master repeats what was free on a silent worker, but not the size.
		label(over(r, "avg_over_time", `clamp_min(max(kontiner_worker_disk_size_bytes{`+of+`}) - max(kontiner_worker_reported_disk_free_bytes{`+of+`}), 0)`), "disk")
}

// volumeQuery is of one node: after a move, an old copy can stay on another.
func volumeQuery(name, node string, r Range) string {
	of := job + `,worker=` + strconv.Quote(node) + `,volume=` + strconv.Quote(name)
	return label(over(r, "avg_over_time", `max(kontiner_volume_used_bytes{`+of+`})`), "disk")
}

// job selects only what the master itself reports: an application that
// Prometheus scrapes too can give its own metrics any name and Box.
const job = `job="kontiner"`

var instanceMetrics = []struct{ what, metric string }{{"cpu", "kontiner_instance_cpu_cores"}, {"memory", "kontiner_instance_memory_bytes"}}

// reporting are the instances with the labels of whose worker reports. The
// master repeats the last use of an instance whose worker is silent. After a
// minute it does not count as known.
func reporting(of string) string {
	const heartbeat = `kontiner_worker_last_heartbeat_timestamp_seconds{` + job + `}`
	return `(kontiner_instance_info{` + of + `} and on (worker) (timestamp(` + heartbeat + `) - ` + heartbeat + ` <= 60))`
}

// over applies function to all of each Step, if the Range is averaged: one
// moment would hide what happened between two values.
func over(r Range, function, query string) string {
	if !r.Averaged() {
		return query
	}
	every := max(Resolution, r.Step/60)
	return fmt.Sprintf("%s((%s)[%ds:%ds])", function, query, int(r.Step.Seconds()), int(every.Seconds()))
}

func label(query, what string) string {
	return `label_replace(` + query + `, "what", "` + what + `", "", "")`
}
