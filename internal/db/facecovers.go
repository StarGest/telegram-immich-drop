package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

func (d *DB) SaveFaceCover(ctx context.Context, personID, assetID string) error {
	_, err := d.ExecContext(ctx,
		`INSERT INTO face_covers(person_id, asset_id) VALUES(?, ?)
		 ON CONFLICT(person_id) DO UPDATE SET asset_id = excluded.asset_id`,
		personID, assetID)
	if err != nil {
		return fmt.Errorf("db: save face cover: %w", err)
	}
	return nil
}

func (d *DB) MarkFaceSeen(ctx context.Context, tgID int64, ids []string, at int64) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("db: mark face seen: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.PrepareContext(ctx,
		`INSERT INTO face_seen(tg_id, person_id, seen_at) VALUES(?, ?, ?)
		 ON CONFLICT(tg_id, person_id) DO UPDATE SET seen_at = excluded.seen_at`)
	if err != nil {
		return fmt.Errorf("db: mark face seen: %w", err)
	}
	defer stmt.Close()
	for _, id := range ids {
		if _, err := stmt.ExecContext(ctx, tgID, id, at); err != nil {
			return fmt.Errorf("db: mark face seen: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("db: mark face seen: %w", err)
	}
	return nil
}

// FaceSeen maps person id to the time it was last shown
func (d *DB) FaceSeen(ctx context.Context, tgID int64) (map[string]int64, error) {
	rows, err := d.QueryContext(ctx, `SELECT person_id, seen_at FROM face_seen WHERE tg_id = ?`, tgID)
	if err != nil {
		return nil, fmt.Errorf("db: face seen: %w", err)
	}
	defer rows.Close()
	out := make(map[string]int64)
	for rows.Next() {
		var id string
		var at int64
		if err := rows.Scan(&id, &at); err != nil {
			return nil, fmt.Errorf("db: face seen scan: %w", err)
		}
		out[id] = at
	}
	return out, rows.Err()
}

func (d *DB) FaceCover(ctx context.Context, personID string) (string, bool, error) {
	var id string
	err := d.QueryRowContext(ctx, `SELECT asset_id FROM face_covers WHERE person_id = ?`, personID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("db: face cover: %w", err)
	}
	return id, true, nil
}

// ForgetPerson drops what the bot kept about a person that no longer exists in immich
func (d *DB) ForgetPerson(ctx context.Context, personID string) error {
	if _, err := d.ExecContext(ctx, `DELETE FROM face_covers WHERE person_id = ?`, personID); err != nil {
		return fmt.Errorf("db: forget person: %w", err)
	}
	if _, err := d.ExecContext(ctx, `DELETE FROM face_seen WHERE person_id = ?`, personID); err != nil {
		return fmt.Errorf("db: forget person: %w", err)
	}
	return nil
}
