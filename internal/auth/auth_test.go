package auth

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/savana-id/kontiner-portal/internal/db"
)

const good = "correct horse battery"

type env struct {
	*Service
	t   *testing.T
	ctx context.Context
	at  time.Time
	dir string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, ctx: t.Context(), at: time.Date(2026, 12, 27, 10, 0, 0, 0, time.UTC), dir: t.TempDir()}
	d, err := db.Open(e.dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if e.Service, err = New(d, e.dir, func() time.Time { return e.at }); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *env) user(name string, role Role, boxes []string) {
	e.t.Helper()
	if err := e.CreateUser(e.ctx, name, good, role, boxes, false); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) signIn(name string) (User, Tokens) {
	e.t.Helper()
	u, t, err := e.SignIn(e.ctx, name, good, "10.0.0.1")
	if err != nil {
		e.t.Fatal(err)
	}
	return u, t
}

func (e *env) sql(query string, args ...any) {
	e.t.Helper()
	if _, err := e.db.ExecContext(e.ctx, query, args...); err != nil {
		e.t.Fatal(err)
	}
}

func TestNewPasswords(t *testing.T) {
	t.Parallel()
	for password, ok := range map[string]bool{
		good: true, "kX9#mQ2$vL7p": true, "tiga kucing oranye": true,
		"short": false, "elevenchars": false, strings.Repeat("a", 40): false, strings.Repeat("xy", 10): false,
		"password1234": false, "P@ssw0rd2026!": false, "qwertyuiop123": false, "adminadmin123": false, "Kontiner2026!": false,
		"123456789012": false, "nadia-nadia-2026": false, strings.Repeat("long enough ", 30): false,
	} {
		if err := CheckNewPassword("nadia", password); (err == nil) != ok || (err != nil && !errors.Is(err, ErrWeakPassword)) {
			t.Errorf("%q: %v, want accepted %v", password, err, ok)
		}
	}
}

func TestPasswordHash(t *testing.T) {
	t.Parallel()
	h := hashPassword(good)
	if !strings.HasPrefix(h, "$argon2id$v=19$m=65536,t=3,p=4$") || h == hashPassword(good) {
		t.Errorf("hash %q is not salted Argon2id", h)
	}
	if !verifyPassword(h, good) || verifyPassword(h, good+"x") || verifyPassword("", "") || verifyPassword("$argon2id$v=19$m=65536,t=3,p=4$$", "") {
		t.Error("verifyPassword accepts a wrong password or a damaged hash")
	}
}

func TestFirstAdmin(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	path, err := e.FirstAdmin(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("password file: %v %v", st, err)
	}
	b, _ := os.ReadFile(path)
	password := strings.TrimSpace(string(b))
	u, _, err := e.SignIn(e.ctx, "admin", password, "10.0.0.1")
	if err != nil || !u.MustChangePassword || u.Role != Admin {
		t.Fatalf("first sign-in: %+v %v", u, err)
	}
	if again, err := e.FirstAdmin(e.ctx); again != "" || err != nil {
		t.Errorf("a second start: %q %v", again, err)
	}
	if _, _, err := e.ChangePassword(e.ctx, u, password, password, "10.0.0.1"); !errors.Is(err, ErrWeakPassword) {
		t.Errorf("keeping the first password: %v", err)
	}
	u, _, err = e.ChangePassword(e.ctx, u, password, good, "10.0.0.1")
	if err != nil || u.MustChangePassword {
		t.Fatalf("change: %+v %v", u, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the password file is still there: %v", err)
	}
	for _, f := range []string{"portal.db", "signing.key"} {
		if st, err := os.Stat(filepath.Join(e.dir, f)); err != nil || st.Mode().Perm() != 0o600 {
			t.Errorf("%s: %v %v", f, st, err)
		}
	}
}

func TestCreateUserRefuses(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.user("nadia", Viewer, nil)
	for name, err := range map[string]error{
		"duplicate":     e.CreateUser(e.ctx, "nadia", good, Viewer, nil, false),
		"name":          e.CreateUser(e.ctx, "Nadia S", good, Viewer, nil, false),
		"role":          e.CreateUser(e.ctx, "a", good, "root", nil, false),
		"limited admin": e.CreateUser(e.ctx, "b", good, Admin, []string{"shop"}, false),
		"password":      e.CreateUser(e.ctx, "c", "password1234", Viewer, nil, false),
	} {
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestBoxLimits(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.user("all", Viewer, nil)
	e.user("shop", Operator, []string{"shop"})
	e.user("none", Viewer, []string{})
	for name, want := range map[string][2]bool{"all": {true, true}, "shop": {true, false}, "none": {false, false}} {
		_, tok := e.signIn(name)
		u, err := e.Authenticate(e.ctx, tok.Access)
		if err != nil || u.MayUseBox("shop") != want[0] || u.MayUseBox("billing") != want[1] {
			t.Errorf("%s: %+v %v", name, u, err)
		}
	}
	if (User{}).MayUseBox("shop") {
		t.Error("nobody may use a Box")
	}
	// A damaged limit must not mean every Box.
	_, tok := e.signIn("shop")
	for _, damaged := range []string{"null", "", "{", `"shop"`} {
		e.sql(`UPDATE users SET boxes = ? WHERE name = 'shop'`, damaged)
		if u, err := e.Authenticate(e.ctx, tok.Access); err == nil {
			t.Errorf("limit %q: %+v", damaged, u)
		}
	}
}

func TestSignInFailuresLookTheSame(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.user("nadia", Viewer, nil)
	e.user("gone", Viewer, nil)
	e.sql(`UPDATE users SET disabled = 1 WHERE name = 'gone'`)
	for _, c := range [][2]string{{"nadia", "wrong password"}, {"ghost", good}, {"gone", good}, {"", ""}, {"nadia", strings.Repeat("x", 1000)}} {
		if _, _, err := e.SignIn(e.ctx, c[0], c[1], "10.0.0.2"); err != ErrSignIn {
			t.Errorf("%q: %v", c[0], err)
		}
	}
}

func TestAccessTokens(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.user("nadia", Viewer, nil)
	e.user("budi", Admin, nil)
	u, tok := e.signIn("nadia")
	budi, _ := e.signIn("budi")

	sign := func(method jwt.SigningMethod, key any, c claims) string {
		s, err := jwt.NewWithClaims(method, c).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	valid := claims{u.session, jwt.RegisteredClaims{Issuer: issuer, Subject: "1", ExpiresAt: jwt.NewNumericDate(e.at.Add(time.Minute))}}
	if _, err := e.Authenticate(e.ctx, sign(jwt.SigningMethodHS256, e.key, valid)); err != nil {
		t.Fatalf("the valid token that the others are made from: %v", err)
	}
	other, noExpiry, foreign, swapped := valid, valid, valid, valid
	other.Session = "unknown"
	noExpiry.ExpiresAt = nil
	foreign.Issuer = "someone"
	swapped.Session = budi.session // nadia's ID with budi's session
	for name, token := range map[string]string{
		"empty": "", "junk": "a.b.c", "changed": tok.Access + "x",
		"other key":       sign(jwt.SigningMethodHS256, []byte("another key of thirty-two bytes!"), valid),
		"no signature":    sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, valid),
		"other method":    sign(jwt.SigningMethodHS512, e.key, valid),
		"no session":      sign(jwt.SigningMethodHS256, e.key, other),
		"no expiry":       sign(jwt.SigningMethodHS256, e.key, noExpiry),
		"other issuer":    sign(jwt.SigningMethodHS256, e.key, foreign),
		"other's session": sign(jwt.SigningMethodHS256, e.key, swapped),
		"refresh token":   tok.Refresh,
	} {
		if got, err := e.Authenticate(e.ctx, token); err != ErrNoSession {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	e.at = e.at.Add(AccessLife + time.Second)
	if _, err := e.Authenticate(e.ctx, tok.Access); err != ErrNoSession {
		t.Errorf("expired: %v", err)
	}
}

func TestRevokingWorksAtOnce(t *testing.T) {
	t.Parallel()
	for name, revoke := range map[string]func(e *env, u User) error{
		"sign out": func(e *env, u User) error { return e.SignOut(e.ctx, u) },
		"reset":    func(e *env, u User) error { _, err := e.ResetPassword(e.ctx, u.Name); return err },
		"disabled": func(e *env, _ User) error { e.sql(`UPDATE users SET disabled = 1`); return nil },
		"deleted":  func(e *env, _ User) error { e.sql(`DELETE FROM users`); return nil },
		"new password": func(e *env, u User) error {
			_, _, err := e.ChangePassword(e.ctx, u, good, "another good phrase", "a")
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			e.user("nadia", Viewer, nil)
			u, tok := e.signIn("nadia")
			if _, err := e.Authenticate(e.ctx, tok.Access); err != nil {
				t.Fatal(err)
			}
			if err := revoke(e, u); err != nil {
				t.Fatal(err)
			}
			if _, err := e.Authenticate(e.ctx, tok.Access); err != ErrNoSession {
				t.Errorf("access token: %v", err)
			}
			if _, _, err := e.Refresh(e.ctx, tok.Refresh); !errors.Is(err, ErrNoSession) {
				t.Errorf("refresh token: %v", err)
			}
		})
	}
	// A changed role counts for the next request of the same session.
	e := newEnv(t)
	e.user("nadia", Admin, nil)
	_, tok := e.signIn("nadia")
	e.sql(`UPDATE users SET role = 'viewer'`)
	if u, err := e.Authenticate(e.ctx, tok.Access); err != nil || u.Role != Viewer {
		t.Errorf("after a role change: %+v %v", u, err)
	}
}

func TestRefresh(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.user("nadia", Viewer, nil)
	_, first := e.signIn("nadia")
	_, second, err := e.Refresh(e.ctx, first.Refresh)
	if err != nil || second.Refresh == "" || second.Refresh == first.Refresh {
		t.Fatalf("refresh: %+v %v", second, err)
	}
	// Another tab sent the same token at the same moment.
	e.at = e.at.Add(5 * time.Second)
	if _, tab, err := e.Refresh(e.ctx, first.Refresh); err != nil || tab.Refresh != "" || tab.Access == "" {
		t.Errorf("second tab: %+v %v", tab, err)
	}
	// Later, the used token was copied: the session ends for both.
	e.at = e.at.Add(time.Minute)
	if _, _, err := e.Refresh(e.ctx, first.Refresh); !errors.Is(err, ErrNoSession) {
		t.Errorf("used token: %v", err)
	}
	if _, _, err := e.Refresh(e.ctx, second.Refresh); !errors.Is(err, ErrNoSession) {
		t.Errorf("the session goes on after a used token: %v", err)
	}

	_, tok := e.signIn("nadia")
	e.at = e.at.Add(RefreshLife + time.Second)
	if _, _, err := e.Refresh(e.ctx, tok.Refresh); !errors.Is(err, ErrNoSession) {
		t.Errorf("expired: %v", err)
	}
	for _, junk := range []string{"", ".", "x", "x.y"} {
		if _, _, err := e.Refresh(e.ctx, junk); !errors.Is(err, ErrNoSession) {
			t.Errorf("%q: %v", junk, err)
		}
	}
	var stored string
	_, tok = e.signIn("nadia")
	if err := e.db.QueryRow(`SELECT refresh_hash FROM sessions`).Scan(&stored); err != nil || strings.Contains(tok.Refresh, stored) {
		t.Errorf("the refresh token is stored as it is: %v", err)
	}
}

func TestRefreshAtTheSameTimeRotatesOnce(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.user("nadia", Viewer, nil)
	_, tok := e.signIn("nadia")
	var wg sync.WaitGroup
	rotated := make(chan string, 8)
	for range 8 {
		wg.Go(func() {
			_, got, err := e.Refresh(e.ctx, tok.Refresh)
			if err != nil {
				t.Error(err)
			}
			if got.Refresh != "" {
				rotated <- got.Refresh
			}
		})
	}
	wg.Wait()
	if len(rotated) != 1 {
		t.Errorf("%d new refresh tokens, want 1", len(rotated))
	}
}

func TestSignInDelay(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.user("nadia", Viewer, nil)
	try := func(name, password, address string) error {
		_, _, err := e.SignIn(e.ctx, name, password, address)
		return err
	}
	var early ErrTooEarly
	last := time.Duration(0)
	for i := range 12 {
		if err := try("nadia", "wrong", "10.0.0.1"); err != ErrSignIn {
			t.Fatalf("attempt %d: %v", i, err)
		}
		if i < userAttempts-1 {
			continue
		}
		if err := try("nadia", good, "10.0.0.1"); !errors.As(err, &early) {
			t.Fatalf("attempt %d: the right password works during the delay: %v", i, err)
		}
		if early.Wait < last || early.Wait > maxDelay {
			t.Errorf("attempt %d: wait %s after %s", i, early.Wait, last)
		}
		last = early.Wait
		e.at = e.at.Add(early.Wait)
	}
	if last != maxDelay {
		t.Errorf("the delay grew to %s, want %s", last, maxDelay)
	}
	if err := try("nadia", "wrong", "10.0.0.1"); err != ErrSignIn {
		t.Fatal(err)
	}
	if err := try("nadia", good, "10.0.0.9"); err != nil {
		t.Errorf("another address is locked out: %v", err)
	}
	e.at = e.at.Add(maxDelay)
	if err := try("nadia", good, "10.0.0.1"); err != nil {
		t.Errorf("no hard lockout: %v", err)
	}
}

func TestSignInDelayAcrossUsers(t *testing.T) {
	t.Parallel()
	var th throttle
	now := time.Now()
	for i := range addressAttempts {
		if w := th.start("user"+string(rune('a'+i)), "10.0.0.1", now); w != 0 {
			t.Fatalf("attempt %d waits %s", i, w)
		}
	}
	if th.start("fresh", "10.0.0.1", now) == 0 {
		t.Error("one address may try any number of users")
	}
	if w := th.start("fresh", "10.0.0.2", now); w != 0 {
		t.Errorf("another address waits %s", w)
	}
}
