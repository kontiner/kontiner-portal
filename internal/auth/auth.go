// Package auth holds the portal's users, passwords, sessions, and roles.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// Role is what a user may do. Each role may do all that the one before may.
type Role string

const (
	Viewer   Role = "viewer"
	Operator Role = "operator"
	Admin    Role = "admin"
)

var ranks = map[Role]int{Viewer: 1, Operator: 2, Admin: 3}

// AtLeast reports whether r includes the rights of min.
func (r Role) AtLeast(min Role) bool { return ranks[r] > 0 && ranks[min] > 0 && ranks[r] >= ranks[min] }

// User is a signed-in user.
type User struct {
	ID   int64  `json:"-"`
	Name string `json:"name"`
	Role Role   `json:"role"`
	// Boxes limits the user to these Boxes; nil means every Box.
	Boxes []string `json:"boxes"`
	// MustChangePassword: nothing else is allowed before that.
	MustChangePassword bool `json:"mustChangePassword"`

	session string
}

// MayUseBox reports whether the user may see box.
func (u User) MayUseBox(box string) bool {
	return u.Role.AtLeast(Viewer) && (u.Boxes == nil || slices.Contains(u.Boxes, box))
}

const (
	// AccessLife is how long an access token is valid.
	AccessLife = 15 * time.Minute
	// RefreshLife is how long a session lasts without being used.
	RefreshLife = 7 * 24 * time.Hour
	// refreshGrace is how long the refresh token before the current one
	// still works: two tabs can send the same one at the same moment.
	refreshGrace = 30 * time.Second
	// passwordFile holds the first admin password until it is changed.
	passwordFile = "first-admin-password"
	issuer       = "kontiner-portal"
)

var (
	// ErrSignIn: wrong name or password, or a disabled user. Which one is
	// not told.
	ErrSignIn = errors.New("wrong user name or password")
	// ErrNoSession: the token is missing, expired, or revoked.
	ErrNoSession = errors.New("sign in again")
)

// ErrTooEarly refuses a sign-in during the delay after failed ones.
type ErrTooEarly struct{ Wait time.Duration }

func (e ErrTooEarly) Error() string {
	return fmt.Sprintf("too many failed attempts: try again in %d s", int(e.Wait/time.Second)+1)
}

// Tokens are what the browser keeps in cookies.
type Tokens struct {
	Access  string
	Refresh string // empty: keep the current one
}

// Service signs users in and checks their tokens.
type Service struct {
	db       *sql.DB
	dir      string
	key      []byte
	now      func() time.Time
	throttle throttle
	hashing  chan struct{} // bounds the memory used by Argon2id
	unknown  string        // a hash to check when the user does not exist
}

// New prepares the service with the signing key in dir. now is nil outside
// tests.
func New(db *sql.DB, dir string, now func() time.Time) (*Service, error) {
	if now == nil {
		now = time.Now
	}
	key, err := signingKey(filepath.Join(dir, "signing.key"))
	if err != nil {
		return nil, err
	}
	return &Service{db: db, dir: dir, key: key, now: now, hashing: make(chan struct{}, 2), unknown: hashPassword(rand.Text())}, nil
}

func signingKey(path string) ([]byte, error) {
	key := make([]byte, 32)
	rand.Read(key) // never fails
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		if key, err = os.ReadFile(path); err == nil && len(key) != 32 {
			err = fmt.Errorf("%s is damaged: delete it, and every user signs in again", path)
		}
		return key, err
	}
	if err != nil {
		return nil, err
	}
	if _, err = f.Write(key); err == nil {
		err = f.Sync()
	}
	return key, errors.Join(err, f.Close())
}

// FirstAdmin creates the user admin with a random password when there are no
// users, and returns the path of the file that holds the password. It
// returns "" when there are users.
func (s *Service) FirstAdmin(ctx context.Context) (string, error) {
	var n int
	if err := s.db.QueryRowContext(ctx, `SELECT count(*) FROM users`).Scan(&n); err != nil || n > 0 {
		return "", err
	}
	password := rand.Text()
	path := filepath.Join(s.dir, passwordFile)
	// A file left by a start that stopped here must not keep looser rights.
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := os.WriteFile(path, []byte(password+"\n"), 0o600); err != nil {
		return "", err
	}
	return path, s.CreateUser(ctx, "admin", password, Admin, nil, true)
}

var userName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

// CreateUser adds a user. boxes nil means every Box; an admin cannot be
// limited. mustChange asks for a new password at the first sign-in.
func (s *Service) CreateUser(ctx context.Context, name, password string, role Role, boxes []string, mustChange bool) error {
	if !userName.MatchString(name) {
		return errors.New("a user name has 1 to 63 of a-z, 0-9, '.', '_', and '-', and starts with a letter or digit")
	}
	if ranks[role] == 0 {
		return fmt.Errorf("unknown role %q", role)
	}
	if role == Admin && boxes != nil {
		return errors.New("an admin cannot be limited to Boxes")
	}
	if err := CheckNewPassword(name, password); err != nil {
		return err
	}
	var limit any
	if boxes != nil {
		b, err := json.Marshal(boxes)
		if err != nil {
			return err
		}
		limit = string(b)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO users (name, password_hash, role, boxes, must_change, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		name, hashPassword(password), role, limit, mustChange, s.now().Unix())
	return err
}

// SignIn checks a name and password and starts a session. address is the
// client's, for the delay after failed attempts.
func (s *Service) SignIn(ctx context.Context, name, password, address string) (User, Tokens, error) {
	if len(name) > 63 || len(password) > maxPassword {
		return User{}, Tokens{}, ErrSignIn
	}
	if wait := s.throttle.start(name, address, s.now()); wait > 0 {
		return User{}, Tokens{}, ErrTooEarly{wait}
	}
	u, hash, disabled, err := s.userBy(ctx, "name", name)
	if errors.Is(err, sql.ErrNoRows) {
		hash = s.unknown // takes as long as for a user that exists
	} else if err != nil {
		return User{}, Tokens{}, err
	}
	good, verr := s.verify(ctx, hash, password)
	if verr != nil {
		return User{}, Tokens{}, verr
	}
	if !good || err != nil || disabled {
		return User{}, Tokens{}, ErrSignIn
	}
	s.throttle.succeeded(name, address)
	t, err := s.startSession(ctx, s.db, &u)
	return u, t, err
}

func (s *Service) verify(ctx context.Context, hash, password string) (bool, error) {
	select {
	case s.hashing <- struct{}{}:
		defer func() { <-s.hashing }()
		return verifyPassword(hash, password), nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

// Known reports whether a user has this name. The activity log leaves out
// other names, since people type their password in the wrong field.
func (s *Service) Known(ctx context.Context, name string) bool {
	_, _, _, err := s.userBy(ctx, "name", name)
	return err == nil
}

func (s *Service) userBy(ctx context.Context, column string, value any) (u User, hash string, disabled bool, err error) {
	u, err = scanUser(s.db.QueryRowContext(ctx, `SELECT id, name, role, boxes, must_change, password_hash, disabled FROM users WHERE `+column+` = ?`, value), &hash, &disabled)
	return u, hash, disabled, err
}

func scanUser(row *sql.Row, more ...any) (User, error) {
	var u User
	var boxes sql.NullString
	if err := row.Scan(append([]any{&u.ID, &u.Name, &u.Role, &boxes, &u.MustChangePassword}, more...)...); err != nil {
		return User{}, err
	}
	if boxes.Valid {
		u.Boxes = []string{}
		if err := json.Unmarshal([]byte(boxes.String), &u.Boxes); err != nil || u.Boxes == nil {
			return User{}, fmt.Errorf("the Box list of user %s is damaged", u.Name) // never fall back to every Box
		}
	}
	return u, nil
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func (s *Service) startSession(ctx context.Context, db execer, u *User) (Tokens, error) {
	now := s.now()
	if _, err := db.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at <= ?`, now.Unix()); err != nil {
		return Tokens{}, err
	}
	u.session = rand.Text()
	secret := rand.Text()
	if _, err := db.ExecContext(ctx, `INSERT INTO sessions (id, user_id, refresh_hash, rotated_at, expires_at) VALUES (?, ?, ?, ?, ?)`,
		u.session, u.ID, digest(secret), now.Unix(), now.Add(RefreshLife).Unix()); err != nil {
		return Tokens{}, err
	}
	access, err := s.accessToken(*u)
	return Tokens{Access: access, Refresh: u.session + "." + secret}, err
}

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

type claims struct {
	Session string `json:"sid"`
	jwt.RegisteredClaims
}

func (s *Service) accessToken(u User) (string, error) {
	now := s.now()
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims{u.session, jwt.RegisteredClaims{
		Issuer: issuer, Subject: strconv.FormatInt(u.ID, 10), IssuedAt: jwt.NewNumericDate(now), ExpiresAt: jwt.NewNumericDate(now.Add(AccessLife)),
	}}).SignedString(s.key)
}

// Authenticate returns the user of an access token. It reads the user and
// the session each time, so a change to either counts at once.
func (s *Service) Authenticate(ctx context.Context, access string) (User, error) {
	var c claims
	_, err := jwt.ParseWithClaims(access, &c, func(*jwt.Token) (any, error) { return s.key, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(issuer), jwt.WithExpirationRequired(), jwt.WithTimeFunc(s.now))
	if err != nil {
		return User{}, ErrNoSession
	}
	u, err := s.sessionUser(ctx, c.Session)
	if err == nil && strconv.FormatInt(u.ID, 10) != c.Subject {
		return User{}, ErrNoSession
	}
	return u, err
}

func (s *Service) sessionUser(ctx context.Context, session string) (User, error) {
	u, err := scanUser(s.db.QueryRowContext(ctx, `SELECT u.id, u.name, u.role, u.boxes, u.must_change FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.id = ? AND s.expires_at > ? AND u.disabled = 0`, session, s.now().Unix()))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNoSession
	}
	u.session = session
	return u, err
}

// Refresh exchanges a refresh token for new tokens. Each token works once;
// one that is used again later was copied, and ends the session.
func (s *Service) Refresh(ctx context.Context, refresh string) (User, Tokens, error) {
	session, secret, ok := strings.Cut(refresh, ".")
	if !ok {
		return User{}, Tokens{}, ErrNoSession
	}
	u, err := s.sessionUser(ctx, session)
	if err != nil {
		return User{}, Tokens{}, err
	}
	now, next := s.now(), rand.Text()
	// One statement decides, so of two calls with one token only one wins.
	res, err := s.db.ExecContext(ctx, `UPDATE sessions SET previous_hash = refresh_hash, refresh_hash = ?, rotated_at = ?, expires_at = ? WHERE id = ? AND refresh_hash = ?`,
		digest(next), now.Unix(), now.Add(RefreshLife).Unix(), session, digest(secret))
	if err != nil {
		return User{}, Tokens{}, err
	}
	t := Tokens{Refresh: session + "." + next}
	if n, err := res.RowsAffected(); err != nil {
		return User{}, Tokens{}, err
	} else if n == 0 {
		var previous string
		var rotated int64
		err := s.db.QueryRowContext(ctx, `SELECT previous_hash, rotated_at FROM sessions WHERE id = ?`, session).Scan(&previous, &rotated)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return User{}, Tokens{}, err
		}
		recent := err == nil && now.Sub(time.Unix(rotated, 0)) <= refreshGrace
		if !recent || subtle.ConstantTimeCompare([]byte(previous), []byte(digest(secret))) != 1 {
			return User{}, Tokens{}, errors.Join(ErrNoSession, s.SignOut(ctx, u))
		}
		t.Refresh = "" // the other call set the new one
	}
	t.Access, err = s.accessToken(u)
	return u, t, err
}

// SignOut ends the user's current session.
func (s *Service) SignOut(ctx context.Context, u User) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, u.session)
	return err
}

// ChangePassword sets a new password after checking the current one, ends
// all of the user's sessions, and starts a new one.
func (s *Service) ChangePassword(ctx context.Context, u User, current, password, address string) (User, Tokens, error) {
	if len(current) > maxPassword {
		return User{}, Tokens{}, ErrSignIn
	}
	if wait := s.throttle.start(u.Name, address, s.now()); wait > 0 {
		return User{}, Tokens{}, ErrTooEarly{wait}
	}
	_, hash, _, err := s.userBy(ctx, "id", u.ID)
	if err != nil {
		return User{}, Tokens{}, err
	}
	if good, err := s.verify(ctx, hash, current); err != nil {
		return User{}, Tokens{}, err
	} else if !good {
		return User{}, Tokens{}, ErrSignIn
	}
	s.throttle.succeeded(u.Name, address)
	if current == password {
		return User{}, Tokens{}, fmt.Errorf("%w: it is the current one", ErrWeakPassword)
	}
	if err := CheckNewPassword(u.Name, password); err != nil {
		return User{}, Tokens{}, err
	}
	t, err := s.setPassword(ctx, &u, password, false)
	return u, t, err
}

// setPassword stores a password and ends the user's sessions. Without
// mustChange it also starts a new one.
func (s *Service) setPassword(ctx context.Context, u *User, password string, mustChange bool) (Tokens, error) {
	hash := hashPassword(password) // slow, so not inside the transaction
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Tokens{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE users SET password_hash = ?, must_change = ? WHERE id = ?`, hash, mustChange, u.ID); err != nil {
		return Tokens{}, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ?`, u.ID); err != nil {
		return Tokens{}, err
	}
	u.MustChangePassword = mustChange
	var t Tokens
	if !mustChange {
		if t, err = s.startSession(ctx, tx, u); err != nil {
			return Tokens{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Tokens{}, err
	}
	if u.Name == "admin" { // the first password no longer works
		if err := os.Remove(filepath.Join(s.dir, passwordFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Printf("portal: delete the file with the old first password: %v", err)
		}
	}
	return t, nil
}

// ResetPassword gives a user a random password, to be changed at the next
// sign-in, and ends their sessions.
func (s *Service) ResetPassword(ctx context.Context, name string) (string, error) {
	u, _, _, err := s.userBy(ctx, "name", name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("no user %q", name)
	}
	if err != nil {
		return "", err
	}
	password := rand.Text()
	_, err = s.setPassword(ctx, &u, password, true)
	return password, err
}
