package prometheus

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestSource(t *testing.T) {
	t.Parallel()
	var none *Source
	if none.Client() != nil || none.Looking() {
		t.Error("nil has a Prometheus")
	}
	c, err := New("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	given := Given(c)
	given.Find(t.Context(), time.Hour, time.Hour) // returns at once
	if given.Client() != c || given.Looking() {
		t.Error("the given Prometheus is not used")
	}
}

// Prometheus is absent, then hangs, starts, and is ready.
func TestFind(t *testing.T) {
	t.Parallel()
	var asked atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/-/ready" {
			t.Errorf("asked for %s", r.URL)
		}
		switch asked.Add(1) {
		case 1:
			http.NotFound(w, r)
		case 2:
			<-r.Context().Done() // until the caller gives up
		case 3:
			http.Redirect(w, r, "/login", http.StatusFound)
		case 4:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	s := Lookout(srv.URL)
	if s.Client() != nil || !s.Looking() {
		t.Fatal("found before looking")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	s.Find(ctx, 10*time.Millisecond, 200*time.Millisecond)
	if s.Client() == nil || s.Looking() || asked.Load() != 5 {
		t.Errorf("found %v after %d tries", s.Client() != nil, asked.Load())
	}
	srv.Close() // down later: it stays, so that the page says so
	if s.Client() == nil {
		t.Error("forgotten")
	}
}

func TestFindStops(t *testing.T) {
	t.Parallel()
	s := Lookout("http://127.0.0.1:1")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { s.Find(ctx, time.Hour, time.Second); close(done) }()
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("still looking")
	}
	if s.Client() != nil || !s.Looking() {
		t.Error("found nothing, but has one")
	}
}
