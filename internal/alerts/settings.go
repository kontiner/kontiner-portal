package alerts

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// The channels.
const (
	Email   = "email"
	Webhook = "webhook"
)

// How the connection to the mail server is protected.
const (
	StartTLS = "starttls"
	TLS      = "tls"
	NoTLS    = "none"
)

// Settings are what an admin can change.
type Settings struct {
	SilentMinutes   int    `json:"silentMinutes"`
	DiskPercent     int    `json:"diskPercent"`
	CertificateDays int    `json:"certificateDays"`
	ReadyMinutes    int    `json:"readyMinutes"`
	MemoryPercent   int    `json:"memoryPercent"` // of the limit
	Mail            Mail   `json:"mail"`          // off without a host
	Webhook         string `json:"webhook"`       // the URL, which may hold a key; "" is off
}

// Mail is the mail server and who gets the messages.
type Mail struct {
	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Security string   `json:"security"`
	User     string   `json:"user"`
	Password string   `json:"password"`
	From     string   `json:"from"`
	To       []string `json:"to"`
}

// Defaults apply until an admin saves other settings.
var Defaults = Settings{SilentMinutes: 5, DiskPercent: 85, CertificateDays: 60,
	ReadyMinutes:  5,
	MemoryPercent: 90,
	Mail:          Mail{Port: 587, Security: StartTLS, To: []string{}}}

// ErrInvalid is why settings are refused, as a sentence for the admin.
type ErrInvalid string

func (e ErrInvalid) Error() string { return string(e) }

func (s Settings) channels() []string {
	var out []string
	if s.Mail.Host != "" {
		out = append(out, Email)
	}
	if s.Webhook != "" {
		out = append(out, Webhook)
	}
	return out
}

var hostRE = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)

func (s *Settings) check() error {
	if s.SilentMinutes < 1 || s.SilentMinutes > 1440 {
		return ErrInvalid("Give 1 to 1440 minutes for a node that stops reporting.")
	}
	if s.DiskPercent < 50 || s.DiskPercent > 99 {
		return ErrInvalid("Give 50 to 99 percent for a full disk.")
	}
	if s.CertificateDays < 1 || s.CertificateDays > 60 { // kt setup portal renews it no sooner
		return ErrInvalid("Give 1 to 60 days for the certificate.")
	}
	if s.ReadyMinutes < 1 || s.ReadyMinutes > 1440 {
		return ErrInvalid("Give 1 to 1440 minutes for too few ready instances.")
	}
	if s.MemoryPercent < 50 || s.MemoryPercent > 99 {
		return ErrInvalid("Give 50 to 99 percent for the memory of an instance.")
	}
	if s.Webhook != "" {
		u, err := url.Parse(s.Webhook)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || len(s.Webhook) > 2048 {
			return ErrInvalid("The webhook must be an address that starts with https:// or http://.")
		}
	}
	m := &s.Mail
	if m.Host == "" {
		s.Mail = Defaults.Mail
		return nil
	}
	if !hostRE.MatchString(m.Host) || m.Port < 1 || m.Port > 65535 {
		return ErrInvalid("The mail server needs a host name and a port from 1 to 65535.")
	}
	if m.Security != StartTLS && m.Security != TLS && m.Security != NoTLS {
		return ErrInvalid("Choose how to protect the connection to the mail server.")
	}
	if m.Security == NoTLS && m.User != "" {
		return ErrInvalid("Signing in to the mail server needs TLS, or the password could be read on the way.")
	}
	if m.User == "" {
		m.Password = ""
	}
	if !address(m.From) {
		return ErrInvalid("Give one address as the sender.")
	}
	if len(m.To) < 1 || len(m.To) > 20 {
		return ErrInvalid("Give 1 to 20 addresses to send to.")
	}
	for _, to := range m.To {
		if !address(to) {
			return ErrInvalid("Not an address: " + to)
		}
	}
	return nil
}

// address reports whether s is one plain address, without a name.
func address(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Address == s && !strings.ContainsAny(s, "\r\n \"<>") && len(s) <= 254
}

// Settings returns the current settings.
func (s *Service) Settings(ctx context.Context) (Settings, error) {
	out := Defaults
	var raw []byte
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE name = 'alerts'`).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err == nil {
		err = json.Unmarshal(raw, &out)
	}
	return out, err
}

// Change are new settings. A nil Password or Webhook keeps the current one,
// which the page never gets to see.
type Change struct {
	SilentMinutes   int     `json:"silentMinutes"`
	DiskPercent     int     `json:"diskPercent"`
	CertificateDays int     `json:"certificateDays"`
	ReadyMinutes    int     `json:"readyMinutes"`
	MemoryPercent   int     `json:"memoryPercent"`
	Mail            Mail    `json:"mail"` // Password is ignored
	Password        *string `json:"password"`
	Webhook         *string `json:"webhook"`
}

// Save stores new settings.
func (s *Service) Save(ctx context.Context, c Change) (Settings, error) {
	old, err := s.Settings(ctx)
	if err != nil {
		return old, err
	}
	set := Settings{SilentMinutes: c.SilentMinutes, DiskPercent: c.DiskPercent, CertificateDays: c.CertificateDays,
		ReadyMinutes:  c.ReadyMinutes,
		MemoryPercent: c.MemoryPercent,
		Mail:          c.Mail, Webhook: old.Webhook}
	if set.Mail.To == nil {
		set.Mail.To = []string{}
	}
	if c.Webhook != nil {
		set.Webhook = strings.TrimSpace(*c.Webhook)
	}
	set.Mail.Password = old.Mail.Password
	if c.Password != nil {
		set.Mail.Password = *c.Password
	} else if n, o := set.Mail, old.Mail; o.Password != "" && n.Host != "" && n.User != "" &&
		(n.Host != o.Host || n.Port != o.Port || n.User != o.User || n.Security != o.Security) {
		return old, ErrInvalid("Give the password of the mail server again: the server or the user is another one.")
	}
	if err := set.check(); err != nil {
		return old, err
	}
	raw, err := json.Marshal(set)
	if err != nil {
		return old, err
	}
	if _, err := s.db.ExecContext(ctx, `INSERT INTO settings (name, value) VALUES ('alerts', ?) ON CONFLICT (name) DO UPDATE SET value = excluded.value`, string(raw)); err != nil {
		return old, err
	}
	s.mu.Lock()
	for _, d := range s.delivery { // try again now
		d.next, d.pause = time.Time{}, 30*time.Second
	}
	s.mu.Unlock()
	return set, nil
}
