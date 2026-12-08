package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

func (d *DB) MetaGet(ctx context.Context, key string) (string, bool, error) {
	var value string
	err := d.QueryRowContext(ctx, `SELECT value FROM meta WHERE key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("db: meta get: %w", err)
	}
	return value, true, nil
}

func (d *DB) MetaSet(ctx context.Context, key, value string) error {
	_, err := d.ExecContext(ctx,
		`INSERT INTO meta (key, value) VALUES (?, ?)
		 ON CONFLICT (key) DO UPDATE SET value = excluded.value`,
		key, value,
	)
	if err != nil {
		return fmt.Errorf("db: meta set: %w", err)
	}
	return nil
}
