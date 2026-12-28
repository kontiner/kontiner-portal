// Package audit is the portal's activity log.
package audit

import (
	"context"
	"database/sql"
	"log"
	"time"
)

// keep is how long an entry stays.
const keep = 365 * 24 * time.Hour

// Entry is one action. It never holds a password or a Secret value.
type Entry struct {
	At     time.Time `json:"at"`
	User   string    `json:"user"`
	Action string    `json:"action"`
	Target string    `json:"target"`
	Result string    `json:"result"`
	Source string    `json:"source"` // the client's address
}

// Log writes and reads the activity log.
type Log struct{ DB *sql.DB }

// Add records e. A failure is only logged: the action has already happened.
func (l Log) Add(ctx context.Context, e Entry) {
	ctx = context.WithoutCancel(ctx) // also when the browser went away
	_, err := l.DB.ExecContext(ctx, `INSERT INTO activity (at, user, action, target, result, source) VALUES (?, ?, ?, ?, ?, ?)`,
		e.At.Unix(), e.User, e.Action, e.Target, e.Result, e.Source)
	if err == nil {
		_, err = l.DB.ExecContext(ctx, `DELETE FROM activity WHERE at < ?`, e.At.Add(-keep).Unix())
	}
	if err != nil {
		log.Printf("portal: activity log: %v", err)
	}
}

// List returns the newest entries first.
func (l Log) List(ctx context.Context, limit int) ([]Entry, error) {
	rows, err := l.DB.QueryContext(ctx, `SELECT at, user, action, target, result, source FROM activity ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Entry{}
	for rows.Next() {
		var e Entry
		var at int64
		if err := rows.Scan(&at, &e.User, &e.Action, &e.Target, &e.Result, &e.Source); err != nil {
			return nil, err
		}
		e.At = time.Unix(at, 0)
		out = append(out, e)
	}
	return out, rows.Err()
}
