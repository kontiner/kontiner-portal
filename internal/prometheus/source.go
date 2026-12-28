package prometheus

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"
)

// InCluster is the Prometheus of kt setup monitoring, for a Box that it is
// shared with.
const InCluster = "http://prometheus.monitoring:9090"

// Source is where the usage history comes from. A nil Source has none.
type Source struct {
	client  atomic.Pointer[Client]
	address string // where Find looks; "" for a Prometheus that was given
}

// Given returns the Source for a Prometheus that the user named. It is not
// checked, so that a problem with it is shown.
func Given(c *Client) *Source {
	s := &Source{}
	s.client.Store(c)
	return s
}

// Lookout returns a Source without a Prometheus until Find finds the one at
// address.
func Lookout(address string) *Source { return &Source{address: address} }

// Client returns the Prometheus, or nil while there is none. Once found it
// stays: when it is down later, that is a problem to show.
func (s *Source) Client() *Client {
	if s == nil {
		return nil
	}
	return s.client.Load()
}

// Looking reports whether the Prometheus is still being looked for.
func (s *Source) Looking() bool { return s != nil && s.address != "" && s.Client() == nil }

// Find asks every so often, each time for at most timeout, whether the
// Prometheus is ready. It returns once it is, or when ctx ends.
func (s *Source) Find(ctx context.Context, every, timeout time.Duration) {
	if !s.Looking() {
		return
	}
	c, err := New(s.address)
	if err != nil {
		log.Printf("portal: %v", err)
		return
	}
	for first := true; ; first = false {
		if c.ready(ctx, s.address, timeout) {
			s.client.Store(c)
			log.Printf("portal: found Prometheus at %s: the usage history is on", s.address)
			return
		}
		if first && ctx.Err() == nil {
			log.Printf("portal: no Prometheus at %s yet: the usage history is off until there is one", s.address)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(every):
		}
	}
}

func (c *Client) ready(ctx context.Context, address string, timeout time.Duration) bool {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	u, err := url.JoinPath(address, "-/ready")
	if err != nil {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false
	}
	res, err := c.client.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	return res.StatusCode == http.StatusOK
}
