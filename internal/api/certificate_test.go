package api

import (
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

func TestCertificate(t *testing.T) {
	t.Parallel()
	const day = 24 * time.Hour
	for left, want := range map[time.Duration]Certificate{
		300 * day: {}, 61 * day: {}, 59 * day: {Renew: true}, time.Hour: {Renew: true}, -time.Hour: {Renew: true, Expired: true},
	} {
		s := &server{Config: Config{Expires: time.Now().Add(left)}}
		w := httptest.NewRecorder()
		s.certificate(w, nil, auth.User{})
		var got Certificate
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if !got.Expires.Equal(s.Expires) || got.Renew != want.Renew || got.Expired != want.Expired {
			t.Errorf("%v left: %+v", left, got)
		}
	}
}
