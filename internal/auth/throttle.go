package auth

import (
	"sync"
	"time"
)

const (
	userAttempts    = 3  // free attempts for one user from one address
	addressAttempts = 20 // and for all users from one address
	maxDelay        = 5 * time.Minute
	forgetAfter     = time.Hour
	maxTracked      = 10000
)

// throttle delays password guessing. A delay belongs to an address, so
// guessing from one place never locks a user out at another.
type throttle struct {
	mu   sync.Mutex
	seen map[string]*attempts
}

type attempts struct {
	count int
	last  time.Time
	next  time.Time // no attempt before this
}

// start counts an attempt as failed before the password is checked, so that
// attempts sent at once are all counted. It returns how long to wait when
// the attempt is too early; that attempt is not counted.
func (t *throttle) start(user, address string, now time.Time) time.Duration {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.seen == nil {
		t.seen = map[string]*attempts{}
	}
	if len(t.seen) >= maxTracked {
		for k, a := range t.seen {
			if now.Sub(a.last) > forgetAfter || len(t.seen) >= maxTracked {
				delete(t.seen, k)
			}
		}
	}
	keys := map[string]int{"user " + address + " " + user: userAttempts, "address " + address: addressAttempts}
	for k := range keys {
		if a := t.seen[k]; a != nil && now.Sub(a.last) <= forgetAfter && now.Before(a.next) {
			return a.next.Sub(now)
		}
	}
	for k, free := range keys {
		a := t.seen[k]
		if a == nil || now.Sub(a.last) > forgetAfter {
			a = &attempts{}
			t.seen[k] = a
		}
		a.count++
		a.last = now
		if a.count >= free {
			a.next = now.Add(min(maxDelay, time.Second<<min(a.count-free, 20)))
		}
	}
	return 0
}

// succeeded forgets the attempts for the user, and takes this one back from
// the address.
func (t *throttle) succeeded(user, address string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.seen, "user "+address+" "+user)
	if a := t.seen["address "+address]; a != nil {
		if a.count--; a.count < addressAttempts {
			a.next = time.Time{}
		}
	}
}
