package alerts

import (
	"fmt"
	"time"
)

// certificate looks at the certificate that the portal uses the master with.
// Without it nothing else can be read, so this does not ask the master.
func (s *Service) certificate(set Settings, now time.Time) map[key]finding {
	if s.expires.IsZero() {
		return nil
	}
	day := s.expires.UTC().Format(time.DateOnly)
	f := finding{detail: "The certificate was renewed. It expires on " + day + "."}
	switch left := s.expires.Sub(now); {
	case left <= 0:
		f.bad, f.detail = true, "The portal's certificate expired on "+day+", so it cannot use the cluster. Run kt setup portal again."
	case left <= time.Duration(set.CertificateDays)*24*time.Hour:
		f.bad, f.detail = true, fmt.Sprintf("The portal's certificate expires on %s. Run kt setup portal again to renew it.", day)
	}
	f.over = !f.bad
	return map[key]finding{{Certificate, "portal"}: f}
}
