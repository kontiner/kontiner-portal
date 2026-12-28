package audit

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"time"
)

// Start records a change that the cluster has accepted and still has to roll
// out as operation. Its result comes later, with Finish. change says what
// changes, such as "replicas 2 -> 3".
func (l Log) Start(ctx context.Context, e Entry, operation, change string) {
	e.Result = "started: " + change
	l.Add(ctx, e)
	ctx = context.WithoutCancel(ctx)
	// The master can answer a change with an operation that is known already.
	_, err := l.DB.ExecContext(ctx, `INSERT INTO operations (id, at, user, action, target, change, source) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (id) DO NOTHING`, operation, e.At.Unix(), e.User, e.Action, e.Target, change, e.Source)
	if err == nil {
		_, err = l.DB.ExecContext(ctx, `DELETE FROM operations WHERE at < ?`, e.At.Add(-keep).Unix())
	}
	if err != nil {
		log.Printf("portal: activity log: operation %s: %v", operation, err)
	}
}

// Unfinished returns the operations that have no result yet, oldest first.
func (l Log) Unfinished(ctx context.Context) ([]string, error) {
	rows, err := l.DB.QueryContext(ctx, `SELECT id FROM operations WHERE finished = 0 ORDER BY rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// Finish records an operation's result, such as "succeeded", once.
func (l Log) Finish(ctx context.Context, operation string, at time.Time, result string) error {
	tx, err := l.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var e Entry
	var change string
	err = tx.QueryRowContext(ctx, `UPDATE operations SET finished = 1 WHERE id = ? AND finished = 0
		RETURNING user, action, target, change, source`, operation).Scan(&e.User, &e.Action, &e.Target, &change, &e.Source)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO activity (at, user, action, target, result, source) VALUES (?, ?, ?, ?, ?, ?)`,
		at.Unix(), e.User, e.Action, e.Target, result+": "+change, e.Source); err != nil {
		return err
	}
	return tx.Commit()
}
