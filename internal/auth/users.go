package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
)

var (
	// ErrInvalid wraps the reason a user's data is refused.
	ErrInvalid = errors.New("not valid")
	// ErrExists: another user has the name.
	ErrExists = errors.New("a user with this name exists")
	// ErrNoUser: no user has the name.
	ErrNoUser = errors.New("no such user")
	// ErrLastAdmin: without an active admin nobody could manage the portal.
	ErrLastAdmin = errors.New("this is the last active admin")
)

// Access is what a user may use.
type Access struct {
	Role Role
	// Boxes limits the user to these Boxes; nil means every Box.
	Boxes []string
}

// Account is a user as an admin sees it.
type Account struct {
	User
	Disabled bool `json:"disabled"`
}

const maxBoxes = 1000

var (
	userName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)
	boxName  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
)

// ValidBox reports whether s can be the name of a Box.
func ValidBox(s string) bool { return boxName.MatchString(s) }

// normal checks a and returns it with its Boxes sorted, each once, together
// with their form in the database.
func (a Access) normal() (Access, any, error) {
	if ranks[a.Role] == 0 {
		return a, nil, fmt.Errorf("%w: the role is viewer, operator, or admin", ErrInvalid)
	}
	if a.Boxes == nil {
		return a, nil, nil
	}
	if a.Role == Admin {
		return a, nil, fmt.Errorf("%w: an admin cannot be limited to Boxes", ErrInvalid)
	}
	if len(a.Boxes) > maxBoxes {
		return a, nil, fmt.Errorf("%w: at most %d Boxes", ErrInvalid, maxBoxes)
	}
	for _, b := range a.Boxes {
		if !ValidBox(b) {
			return a, nil, fmt.Errorf("%w: %q is not a Box name", ErrInvalid, b)
		}
	}
	boxes := append([]string{}, a.Boxes...) // stays a list when empty: no Box
	slices.Sort(boxes)
	a.Boxes = slices.Compact(boxes)
	b, err := json.Marshal(a.Boxes)
	return a, string(b), err
}

// CreateUser adds a user. mustChange asks for a new password at the first
// sign-in.
func (s *Service) CreateUser(ctx context.Context, name, password string, access Access, mustChange bool) error {
	if !userName.MatchString(name) {
		return fmt.Errorf("%w: a user name has 1 to 63 of a-z, 0-9, '.', '_', and '-', and starts with a letter or digit", ErrInvalid)
	}
	access, boxes, err := access.normal()
	if err != nil {
		return err
	}
	if err := CheckNewPassword(name, password); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `INSERT INTO users (name, password_hash, role, boxes, must_change, created_at) VALUES (?, ?, ?, ?, ?, ?) ON CONFLICT (name) DO NOTHING`,
		name, hashPassword(password), access.Role, boxes, mustChange, s.now().Unix())
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrExists)
	}
	return nil
}

// AddUser is CreateUser with a random first password, which it returns.
func (s *Service) AddUser(ctx context.Context, name string, access Access) (string, error) {
	password := rand.Text()
	return password, s.CreateUser(ctx, name, password, access, true)
}

// Users returns every user, by name.
func (s *Service) Users(ctx context.Context) ([]Account, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, role, boxes, must_change, disabled FROM users ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Account{}
	for rows.Next() {
		var a Account
		if a.User, err = scanUser(rows, &a.Disabled); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// Account returns one user.
func (s *Service) Account(ctx context.Context, name string) (Account, error) {
	u, _, disabled, err := s.userBy(ctx, "name", name)
	if errors.Is(err, sql.ErrNoRows) {
		return Account{}, ErrNoUser
	}
	return Account{u, disabled}, err
}

// ChangeUser sets what a user may use, and disables or enables them. The next
// request of the user sees the change. Another role, or disabling, also ends
// their sessions.
func (s *Service) ChangeUser(ctx context.Context, name string, access Access, disabled bool) error {
	access, boxes, err := access.normal()
	if err != nil {
		return err
	}
	return s.keepingAnAdmin(ctx, func(tx *sql.Tx) (sql.Result, error) {
		if _, err := tx.ExecContext(ctx, `DELETE FROM sessions WHERE user_id IN (SELECT id FROM users WHERE name = ? AND (role <> ? OR ?))`, name, access.Role, disabled); err != nil {
			return nil, err
		}
		return tx.ExecContext(ctx, `UPDATE users SET role = ?, boxes = ?, disabled = ? WHERE name = ?`, access.Role, boxes, disabled, name)
	})
}

// DeleteUser removes a user and ends their sessions. The activity log keeps
// their name.
func (s *Service) DeleteUser(ctx context.Context, name string) error {
	return s.keepingAnAdmin(ctx, func(tx *sql.Tx) (sql.Result, error) {
		return tx.ExecContext(ctx, `DELETE FROM users WHERE name = ?`, name)
	})
}

// keepingAnAdmin runs a change to one user, and undoes it when no active
// admin would be left.
func (s *Service) keepingAnAdmin(ctx context.Context, change func(*sql.Tx) (sql.Result, error)) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := change(tx)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNoUser
	}
	var admins int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE role = 'admin' AND disabled = 0`).Scan(&admins); err != nil {
		return err
	}
	if admins == 0 {
		return ErrLastAdmin
	}
	return tx.Commit()
}

// ResetPassword gives a user a random password, to be changed at the next
// sign-in, and ends their sessions.
func (s *Service) ResetPassword(ctx context.Context, name string) (string, error) {
	u, _, _, err := s.userBy(ctx, "name", name)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNoUser
	}
	if err != nil {
		return "", err
	}
	password := rand.Text()
	_, err = s.setPassword(ctx, &u, password, true)
	return password, err
}
