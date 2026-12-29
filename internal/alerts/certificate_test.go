package alerts

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCertificate(t *testing.T) {
	l := newLab(t)
	const start, end = "started certificate portal", "ended certificate portal"
	l.expires = l.at.Add(60*24*time.Hour + time.Minute)
	l.restart()
	l.want("more than 60 days")
	l.pass(time.Minute)
	l.want("exactly 60 days", start)
	l.want("still")
	l.restart()
	l.want("after a restart")
	l.pass(61 * 24 * time.Hour)
	l.want("expired: it was told")
	l.nodes.err = errors.New("down") // as it is with an expired certificate
	l.want("the master is down")
	l.expires = l.at.Add(365 * 24 * time.Hour)
	l.restart()
	l.want("renewed", end)

	l.expires = l.at.Add(-time.Second)
	l.restart()
	l.want("expired, and the master cannot be asked", start)
	if a, _ := l.Active(t.Context()); len(a) != 1 || !strings.Contains(a[0].Detail, "certificate expired on") {
		t.Errorf("active: %+v", a)
	}
}
