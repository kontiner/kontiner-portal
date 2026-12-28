package auth

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestAddUserRefuses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.user("nadia", Viewer, nil)
	many := slices.Repeat([]string{"shop"}, maxBoxes+1)
	for _, c := range []struct {
		name   string
		access Access
		want   error
	}{
		{"nadia", Access{Role: Viewer}, ErrExists},
		{"Nadia S", Access{Role: Viewer}, ErrInvalid},
		{"", Access{Role: Viewer}, ErrInvalid},
		{"a", Access{Role: "root"}, ErrInvalid},
		{"a", Access{}, ErrInvalid},
		{"a", Access{Admin, []string{"shop"}}, ErrInvalid},
		{"a", Access{Admin, []string{}}, ErrInvalid},
		{"a", Access{Viewer, []string{"Shop!"}}, ErrInvalid},
		{"a", Access{Viewer, many}, ErrInvalid},
	} {
		if _, err := e.AddUser(e.ctx, c.name, c.access); !errors.Is(err, c.want) {
			t.Errorf("%q %v: %v, want %v", c.name, c.access.Role, err, c.want)
		}
	}
	if err := e.CreateUser(e.ctx, "c", "password1234", Access{Role: Viewer}, false); !errors.Is(err, ErrWeakPassword) {
		t.Errorf("weak password: %v", err)
	}
	if users, err := e.Users(e.ctx); err != nil || len(users) != 1 {
		t.Errorf("a refused user was added: %+v %v", users, err)
	}
}

func TestAddUser(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	password, err := e.AddUser(e.ctx, "budi", Access{Operator, []string{"shop", "billing", "shop"}})
	if err != nil {
		t.Fatal(err)
	}
	u, _, err := e.SignIn(e.ctx, "budi", password, "a")
	if err != nil || !u.MustChangePassword || u.Role != Operator || strings.Join(u.Boxes, " ") != "billing shop" {
		t.Errorf("%+v %v", u, err)
	}
}

func TestChangeUserAndSessions(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		access   Access
		disabled bool
		ends     bool
		shop     bool // may use the Box shop afterwards, if the session goes on
	}{
		"no change":   {Access{Operator, []string{"shop"}}, false, false, true},
		"other Boxes": {Access{Operator, []string{"billing"}}, false, false, false},
		"no Box":      {Access{Operator, []string{}}, false, false, false},
		"every Box":   {Access{Operator, nil}, false, false, true},
		"lower role":  {Access{Viewer, []string{"shop"}}, false, true, false},
		"higher role": {Access{Admin, nil}, false, true, false},
		"disabled":    {Access{Operator, []string{"shop"}}, true, true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.user("boss", Admin, nil)
			e.user("budi", Operator, []string{"shop"})
			_, boss := e.signIn("boss")
			_, tok := e.signIn("budi")
			if err := e.ChangeUser(e.ctx, "budi", c.access, c.disabled); err != nil {
				t.Fatal(err)
			}
			u, err := e.Authenticate(e.ctx, tok.Access)
			_, _, rerr := e.Refresh(e.ctx, tok.Refresh)
			if c.ends && (err != ErrNoSession || !errors.Is(rerr, ErrNoSession)) {
				t.Errorf("the session goes on: %v, refresh %v", err, rerr)
			}
			if !c.ends && (err != nil || rerr != nil || u.MayUseBox("shop") != c.shop) {
				t.Errorf("%+v %v, refresh %v", u, err, rerr)
			}
			if _, err := e.Authenticate(e.ctx, boss.Access); err != nil {
				t.Errorf("another user's session ended: %v", err)
			}
			if _, _, err := e.SignIn(e.ctx, "budi", good, "a"); (err == nil) == c.disabled {
				t.Errorf("sign in again: %v", err)
			}
		})
	}
}

// Enabling a user again does not bring the old session back.
func TestEnabledAgain(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.user("boss", Admin, nil)
	e.user("budi", Viewer, nil)
	_, tok := e.signIn("budi")
	for _, disabled := range []bool{true, false} {
		if err := e.ChangeUser(e.ctx, "budi", Access{Role: Viewer}, disabled); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := e.Refresh(e.ctx, tok.Refresh); !errors.Is(err, ErrNoSession) {
		t.Errorf("old session: %v", err)
	}
	e.signIn("budi")
}

func TestLastAdminStays(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.user("boss", Admin, nil)
	e.user("other", Admin, nil)
	if err := e.ChangeUser(e.ctx, "other", Access{Role: Admin}, true); err != nil {
		t.Fatal(err)
	}
	_, tok := e.signIn("boss")
	for name, err := range map[string]error{
		"delete":  e.DeleteUser(e.ctx, "boss"),
		"demote":  e.ChangeUser(e.ctx, "boss", Access{Role: Viewer}, false),
		"disable": e.ChangeUser(e.ctx, "boss", Access{Role: Admin}, true),
	} {
		if err != ErrLastAdmin {
			t.Errorf("%s: %v", name, err)
		}
	}
	if u, err := e.Authenticate(e.ctx, tok.Access); err != nil || u.Role != Admin {
		t.Errorf("a refused change had an effect: %+v %v", u, err)
	}
	if err := e.DeleteUser(e.ctx, "other"); err != nil {
		t.Errorf("a disabled admin: %v", err)
	}
	for name, err := range map[string]error{
		"delete": e.DeleteUser(e.ctx, "ghost"),
		"change": e.ChangeUser(e.ctx, "ghost", Access{Role: Viewer}, false),
	} {
		if err != ErrNoUser {
			t.Errorf("%s nobody: %v", name, err)
		}
	}
}

// Two admins who remove each other at the same moment do not both succeed.
func TestLastAdminAtTheSameTime(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.user("a", Admin, nil)
	e.user("b", Admin, nil)
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, name := range []string{"a", "b"} {
		wg.Go(func() { errs <- e.DeleteUser(e.ctx, name) })
	}
	wg.Wait()
	if first, second := <-errs, <-errs; (first == nil) == (second == nil) {
		t.Errorf("%v and %v, want one refused", first, second)
	}
}
