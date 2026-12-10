package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// KeyTries is the streak of rejected keys and the moment the chat goes quiet
type KeyTries struct {
	Fails       int
	LockedUntil int64
}

func (d *DB) KeyTries(ctx context.Context, tgID int64) (KeyTries, error) {
	var k KeyTries
	err := d.QueryRowContext(ctx,
		`SELECT fails, locked_until FROM key_tries WHERE tg_id = ?`, tgID).
		Scan(&k.Fails, &k.LockedUntil)
	if errors.Is(err, sql.ErrNoRows) {
		return KeyTries{}, nil
	}
	if err != nil {
		return KeyTries{}, fmt.Errorf("db: key tries: %w", err)
	}
	return k, nil
}

// BumpKeyFail counts one bad key and returns the streak length
func (d *DB) BumpKeyFail(ctx context.Context, tgID int64) (int, error) {
	var fails int
	err := d.QueryRowContext(ctx, `
		INSERT INTO key_tries(tg_id, fails) VALUES(?, 1)
		ON CONFLICT(tg_id) DO UPDATE SET fails = fails + 1
		RETURNING fails`, tgID).Scan(&fails)
	if err != nil {
		return 0, fmt.Errorf("db: bump key fail: %w", err)
	}
	return fails, nil
}

func (d *DB) LockKey(ctx context.Context, tgID, until int64) error {
	_, err := d.ExecContext(ctx, `
		INSERT INTO key_tries(tg_id, fails, locked_until) VALUES(?, 0, ?)
		ON CONFLICT(tg_id) DO UPDATE SET locked_until = excluded.locked_until`, tgID, until)
	if err != nil {
		return fmt.Errorf("db: lock key: %w", err)
	}
	return nil
}

func (d *DB) ClearKeyTries(ctx context.Context, tgID int64) error {
	if _, err := d.ExecContext(ctx, `DELETE FROM key_tries WHERE tg_id = ?`, tgID); err != nil {
		return fmt.Errorf("db: clear key tries: %w", err)
	}
	return nil
}
