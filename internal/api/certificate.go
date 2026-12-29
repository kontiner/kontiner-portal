package api

import (
	"net/http"
	"time"

	"github.com/savana-id/kontiner-portal/internal/auth"
)

// renewBefore is when to renew the portal's certificate: kt setup portal
// replaces one that expires sooner than this.
const renewBefore = 60 * 24 * time.Hour

// Certificate is the answer of GET /api/certificate: until when the portal can
// use the cluster.
type Certificate struct {
	Expires time.Time `json:"expires"`
	Renew   bool      `json:"renew"`
	Expired bool      `json:"expired"`
}

func (s *server) certificate(w http.ResponseWriter, _ *http.Request, _ auth.User) {
	left := time.Until(s.Expires)
	writeJSON(w, http.StatusOK, Certificate{Expires: s.Expires, Renew: left <= renewBefore, Expired: left <= 0})
}
