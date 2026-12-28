package prometheus

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var hour = Range{Start: time.Unix(1200, 0), End: time.Unix(1260, 0), Step: 30 * time.Second}

func serve(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := New(srv.URL + "/prom/")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func show(s Series) string {
	var out []string
	for _, v := range s.Values {
		if v == nil {
			out = append(out, "-")
		} else {
			out = append(out, fmt.Sprint(*v))
		}
	}
	return strings.Join(out, " ") + fmt.Sprint(s.Partial)
}

func TestUsage(t *testing.T) {
	t.Parallel()
	c := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/prom/api/v1/query_range" || r.FormValue("start") != "1200" || r.FormValue("end") != "1260" || r.FormValue("step") != "30" {
			t.Errorf("%s %s %v", r.Method, r.URL, r.Form)
		}
		fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[
			{"metric":{"what":"cpu"},"values":[[1200,"0"],[1260,"0.25"]]},
			{"metric":{"what":"cpu missing"},"values":[[1260,"1"]]},
			{"metric":{"what":"memory"},"values":[[1170,"7"],[1200,"NaN"],[1230.0,"1.5e9"],[1260,"+Inf"],[1290,"7"]]},
			{"metric":{"what":"other"},"values":[[1200,"9"]]}]}}`)
	})
	u, err := c.Usage(t.Context(), "shop", "", hour)
	if err != nil {
		t.Fatal(err)
	}
	if got := show(u.CPU); got != "0 - 0.25[2]" { // a gap is not 0
		t.Errorf("CPU %s", got)
	}
	if got := show(u.Memory); got != "- 1.5e+09 -[]" {
		t.Errorf("memory %s", got)
	}
	if u.Disk.Values != nil { // not asked for
		t.Errorf("disk %s", show(u.Disk))
	}
}

func TestBadAnswers(t *testing.T) {
	t.Parallel()
	for name, h := range map[string]http.HandlerFunc{
		"an error": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(422)
			fmt.Fprint(w, `{"status":"error","error":"bad"}`)
		},
		"not Prometheus": func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `<html>`) },
		"another type": func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"vector","result":[]}}`)
		},
		"a strange value": func(w http.ResponseWriter, _ *http.Request) {
			fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[{"values":[[1,"x"]]}]}}`)
		},
		"a redirect": func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/elsewhere", http.StatusTemporaryRedirect)
		},
	} {
		if _, err := serve(t, h).Usage(t.Context(), "shop", "", hour); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}

func TestQueryKeepsToTheBox(t *testing.T) {
	t.Parallel()
	if q := usageQuery(`a"} or up{x="`, "", hour); strings.Count(q, `up{x=`) != strings.Count(q, `box="a\"} or up{x=\""`) {
		t.Errorf("the Box is not quoted: %s", q)
	}
	// Every selector is of the master's own metrics, and all but the
	// heartbeats are of the Box.
	q := usageQuery("shop", "", hour)
	for _, part := range strings.Split(q, "kontiner_")[1:] {
		metric, rest, _ := strings.Cut(part, "{")
		if !strings.HasPrefix(rest, `job="kontiner"`) || (!strings.HasPrefix(rest, `job="kontiner",box="shop"`) && !strings.HasPrefix(metric, "worker_")) {
			t.Errorf("%s is not limited: %s", metric, rest)
		}
	}
}

func TestQueryKeepsToTheWorkload(t *testing.T) {
	t.Parallel()
	const bad = `a"} or up{x="`
	if q := usageQuery("shop", bad, hour); strings.Count(q, `up{x=`) != strings.Count(q, `workload="a\"} or up{x=\""`) {
		t.Errorf("the workload is not quoted: %s", q)
	}
	q := usageQuery("shop", "web", hour)
	for _, part := range strings.Split(q, "kontiner_")[1:] {
		metric, rest, _ := strings.Cut(part, "{")
		if !strings.HasPrefix(rest, `job="kontiner",box="shop",workload="web"`) && !strings.HasPrefix(metric, "worker_") {
			t.Errorf("%s is not limited: %s", metric, rest)
		}
	}
	// 0 needs the workload itself: the Box can be older.
	if strings.Contains(q, "box_revision") {
		t.Error(q)
	}
}

func TestQueryKeepsToTheInstance(t *testing.T) {
	t.Parallel()
	const bad = `a"} or up{x="`
	if q := instanceQuery("shop", bad, hour); strings.Count(q, `up{x=`) != strings.Count(q, `instance_id="a\"} or up{x=\""`) {
		t.Errorf("the instance is not quoted: %s", q)
	}
	q := instanceQuery("shop", "web-1", hour)
	for _, part := range strings.Split(q, "kontiner_")[1:] {
		metric, rest, _ := strings.Cut(part, "{")
		if !strings.HasPrefix(rest, `job="kontiner",box="shop",instance_id="web-1"`) && !strings.HasPrefix(metric, "worker_") {
			t.Errorf("%s is not limited: %s", metric, rest)
		}
	}
	// What a silent worker said last does not count.
	if strings.Count(q, "<= 60") != 2 || strings.Contains(q, "over_time") {
		t.Error(q)
	}
	if q := instanceQuery("shop", "web-1", Range{Step: time.Hour}); strings.Count(q, "avg_over_time(") != 2 {
		t.Error(q)
	}
}

func TestQueryKeepsToTheNode(t *testing.T) {
	t.Parallel()
	const bad = `a"} or up{x="`
	if q := nodeQuery(bad, hour); strings.Count(q, `up{x=`) != strings.Count(q, `worker="a\"} or up{x=\""`) {
		t.Errorf("the node is not quoted: %s", q)
	}
	for r, averages := range map[Range]int{hour: 0, {Step: time.Hour}: 3} {
		q := nodeQuery("w1", r)
		if strings.Count(q, `{job="kontiner",worker="w1"}`) != 4 || strings.Count(q, "{") != 4 || strings.Count(q, "avg_over_time(") != averages {
			t.Error(q)
		}
		parts := strings.Split(q, " or ")
		for i, want := range [][]string{{"host_cpu_used_cores{", `"cpu"`}, {"host_memory_used_bytes{", `"memory"`}, {"disk_size_bytes{", " - max(kontiner_worker_reported_disk_free_bytes{", `"disk"`}} {
			for _, w := range want {
				if len(parts) != 3 || !strings.Contains(parts[i], w) {
					t.Errorf("no %s in part %d: %s", w, i, q)
				}
			}
		}
	}
}

func TestQueryKeepsToTheVolume(t *testing.T) {
	t.Parallel()
	const bad = `a"} or up{x="`
	for _, q := range []string{volumeQuery(bad, "w1", hour), volumeQuery("data", bad, hour)} {
		if strings.Count(q, `up{x=`) != 1 || strings.Count(q, `="a\"} or up{x=\""`) != 1 {
			t.Errorf("not quoted: %s", q)
		}
	}
	for r, averages := range map[Range]int{hour: 0, {Step: time.Hour}: 1} {
		q := volumeQuery("data", "w1", r)
		if !strings.Contains(q, `kontiner_volume_used_bytes{job="kontiner",worker="w1",volume="data"}`) || strings.Count(q, "{") != 1 || strings.Count(q, "avg_over_time(") != averages {
			t.Error(q)
		}
	}
}

func TestVolume(t *testing.T) {
	t.Parallel()
	c := serve(t, func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"status":"success","data":{"resultType":"matrix","result":[
			{"metric":{"what":"disk"},"values":[[1200,"0"],[1260,"4096"]]},
			{"metric":{"what":"cpu"},"values":[[1200,"9"]]}]}}`)
	})
	u, err := c.Volume(t.Context(), "data", "w1", hour)
	if err != nil {
		t.Fatal(err)
	}
	if got := show(u.Disk); got != "0 - 4096[]" || u.CPU.Values != nil || u.Memory.Values != nil {
		t.Errorf("%s, %+v", got, u)
	}
}

func TestAddress(t *testing.T) {
	t.Parallel()
	for address, ok := range map[string]bool{
		"http://127.0.0.1:9090": true, "https://prometheus.example/path/": true,
		"": false, "127.0.0.1:9090": false, "ftp://host": false, "http://": false, "http://host?x=1": false,
		"http://user:hidden@host": false, "http://ho st:hidden": false,
	} {
		_, err := New(address)
		if (err == nil) != ok {
			t.Errorf("%q: %v", address, err)
		}
		if err != nil && strings.Contains(err.Error(), "hidden") {
			t.Errorf("the error repeats the password: %v", err)
		}
	}
}

func TestBetween(t *testing.T) {
	t.Parallel()
	end := time.Date(2026, 12, 28, 4, 0, 14, 0, time.UTC)
	const day = 24 * time.Hour
	for span, want := range map[time.Duration]struct {
		step   time.Duration
		values int
	}{
		0: {30 * time.Second, 1}, time.Minute: {30 * time.Second, 2}, time.Hour: {30 * time.Second, 120}, 6 * time.Hour: {2 * time.Minute, 180},
		day: {10 * time.Minute, 144}, 7 * day: {time.Hour, 168}, 15 * day: {2 * time.Hour, 180}, 16 * day: {6 * time.Hour, 64},
	} {
		r := Between(end.Add(-span), end)
		if r.Step != want.step || r.points() != want.values || !r.End.Equal(end.Add(-14*time.Second)) || (span > 0 && r.Start.Before(end.Add(-span))) {
			t.Errorf("%s: %+v, %d values, want %+v", span, r, r.points(), want)
		}
	}
}

func TestLongRangesAreAveraged(t *testing.T) {
	t.Parallel()
	if q := usageQuery("shop", "", hour); strings.Contains(q, "over_time") {
		t.Errorf("one hour: %s", q)
	}
	for step, window := range map[time.Duration]string{2 * time.Minute: "[120s:30s]", time.Hour: "[3600s:60s]", 2 * time.Hour: "[7200s:120s]"} {
		q := usageQuery("shop", "", Range{Step: step})
		if strings.Count(q, "avg_over_time(") != 2 || strings.Count(q, "max_over_time(") != 2 || strings.Count(q, window) != 4 {
			t.Errorf("%s: %s", step, q)
		}
	}
}
