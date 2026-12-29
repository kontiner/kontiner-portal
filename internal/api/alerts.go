package api

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"

	"github.com/savana-id/kontiner-portal/internal/alerts"
	"github.com/savana-id/kontiner-portal/internal/auth"
)

// Alerts is the answer of GET /api/alerts.
type Alerts struct {
	Active   []alerts.Alert `json:"active"`
	Settings AlertSettings  `json:"settings"`
	// Problems says why each channel cannot deliver now.
	Problems map[string]string `json:"problems"`
}

// AlertSettings are the settings without the mail password and without the path
// of the webhook, which often holds a key.
type AlertSettings struct {
	SilentMinutes   int         `json:"silentMinutes"`
	DiskPercent     int         `json:"diskPercent"`
	CertificateDays int         `json:"certificateDays"`
	ReadyMinutes    int         `json:"readyMinutes"`
	MemoryPercent   int         `json:"memoryPercent"`
	Mail            alerts.Mail `json:"mail"` // Password is always ""
	HasPassword     bool        `json:"hasPassword"`
	WebhookHost     string      `json:"webhookHost"` // "" when there is none
}

func shownSettings(s alerts.Settings) AlertSettings {
	out := AlertSettings{SilentMinutes: s.SilentMinutes, DiskPercent: s.DiskPercent, CertificateDays: s.CertificateDays,
		ReadyMinutes:  s.ReadyMinutes,
		MemoryPercent: s.MemoryPercent,
		Mail:          s.Mail, HasPassword: s.Mail.Password != ""}
	out.Mail.Password = ""
	if u, err := url.Parse(s.Webhook); err == nil {
		out.WebhookHost = u.Host
	}
	return out
}

func (s *server) getAlerts(w http.ResponseWriter, r *http.Request, _ auth.User) {
	set, err := s.Alerts.Settings(r.Context())
	if err != nil {
		sessionError(w, r, err)
		return
	}
	active, err := s.Alerts.Active(r.Context())
	if err != nil {
		sessionError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, Alerts{Active: active, Settings: shownSettings(set), Problems: s.Alerts.Problems()})
}

func (s *server) setAlerts(w http.ResponseWriter, r *http.Request, u auth.User) {
	var req alerts.Change
	if !decode(w, r, &req) {
		return
	}
	set, err := s.Alerts.Save(r.Context(), req)
	if bad := alerts.ErrInvalid(""); errors.As(err, &bad) {
		writeError(w, http.StatusBadRequest, "invalid", bad.Error())
		return
	}
	if err != nil {
		sessionError(w, r, err)
		return
	}
	shown := shownSettings(set)
	onOff := func(where string) string {
		if where == "" {
			return "off"
		}
		return where
	}
	s.record(r, u.Name, "change alerts", fmt.Sprintf("done: node silent for %d min, disk over %d%%, certificate within %d days, "+
		"too few ready for %d min, "+
		"memory over %d%%, "+
		"email %s, webhook %s",
		set.SilentMinutes, set.DiskPercent, set.CertificateDays,
		set.ReadyMinutes,
		set.MemoryPercent,
		onOff(set.Mail.Host), onOff(shown.WebhookHost)))
	writeJSON(w, http.StatusOK, shown)
}

// AlertTest is the answer of POST /api/alerts/test: what went wrong by channel,
// "" when the message was sent.
type AlertTest struct {
	Channels map[string]string `json:"channels"`
}

func (s *server) testAlerts(w http.ResponseWriter, r *http.Request, u auth.User) {
	res, err := s.Alerts.Test(r.Context())
	if err != nil {
		sessionError(w, r, err)
		return
	}
	s.record(r, u.Name, "send test alert", "done")
	writeJSON(w, http.StatusOK, AlertTest{res})
}
