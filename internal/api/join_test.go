package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/savana-id/kontiner/sdk"
)

const joinSecret = "0123abcd.the-secret-part"

type joinCluster struct {
	fakeCluster
	ttl []time.Duration
	err error
}

func (c *joinCluster) CreateJoinToken(_ context.Context, ttl time.Duration) (*sdk.JoinToken, error) {
	c.ttl = append(c.ttl, ttl)
	if c.err != nil {
		return nil, c.err
	}
	return &sdk.JoinToken{Token: joinSecret, ExpiresAt: time.Now().Add(ttl), CASHA256: "sha256:ab", Version: "0.1.62"}, nil
}

// Not parallel: it reads the portal's log.
func TestJoinToken(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	cluster := &joinCluster{fakeCluster: simulated}
	p := newPortal(t, cluster)
	const path = "/api/nodes/join-token"

	for _, who := range []string{"viewer", "operator", "shop-operator"} {
		if res, body := p.do(p.signIn(who), "POST", path, ""); res.StatusCode != 403 || strings.Contains(body, joinSecret) {
			t.Errorf("%s: %d %s", who, res.StatusCode, body)
		}
	}
	if res, _ := p.do(p.browser(), "POST", path, ""); res.StatusCode != 401 {
		t.Errorf("nobody: %d", res.StatusCode)
	}
	if len(cluster.ttl) != 0 {
		t.Fatalf("%d tokens were issued for users who may not", len(cluster.ttl))
	}

	c := p.signIn("admin")
	res, body := p.do(c, "POST", path, "")
	var got JoinToken
	if err := json.Unmarshal([]byte(body), &got); err != nil || res.StatusCode != 201 || res.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %s %v", res.StatusCode, body, res.Header)
	}
	if want := (JoinToken{joinSecret, 900, "sha256:ab", "0.1.62", "https://10.0.0.5:9433"}); got != want || cluster.ttl[0] != 15*time.Minute {
		t.Errorf("got %+v for %v", got, cluster.ttl)
	}

	for _, f := range []struct {
		err          error
		code, result string
	}{
		{&sdk.APIError{Status: 409, Code: "incompatible_version"}, "cluster_too_old", "failed: this version"},
		{&sdk.TransportError{Err: errors.New("down")}, "cluster_unreachable", "unknown: "},
		{&sdk.APIError{Status: 500, Code: "internal"}, "cluster_error", "failed: the master"},
	} {
		cluster.err = f.err
		if res, body := p.do(c, "POST", path, ""); res.StatusCode != 502 || !strings.Contains(body, `"`+f.code+`"`) {
			t.Errorf("%s: %d %s", f.code, res.StatusCode, body)
		}
		entries, err := p.cfg.Log.List(t.Context(), 100, 0, "")
		if err != nil || len(entries) == 0 || entries[0].Action != "create join token" || !strings.HasPrefix(entries[0].Result, f.result) {
			t.Errorf("%s: %+v %v", f.code, entries[0], err)
		}
	}
	entries, _ := p.cfg.Log.List(t.Context(), 100, 0, "")
	all := fmt.Sprint(entries) + logged.String()
	if !strings.Contains(all, "succeeded: valid for 15m0s") {
		t.Errorf("no record: %s", all)
	}
	if strings.Contains(all, "secret-part") || strings.Contains(all, "0123abcd") {
		t.Errorf("a log has the token: %s", all)
	}
}
