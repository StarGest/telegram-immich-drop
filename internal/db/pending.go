package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	PendingImmichKey  = "immich_key"
	PendingDate       = "date"
	PendingGeoText    = "geo_text"
	PendingDesc       = "description"
	PendingAlbumName  = "album_name"
	PendingPeriodName = "period_album_name"
	PendingPeriodDur  = "period_album_duration"
	PendingSearch     = "search"
	PendingGPXRange   = "gpx_range"

	// album manager, the album and link ids live in users.album_ctx and link_ctx
	PendingAlbumNew       = "album_new"
	PendingAlbumFirstDesc = "album_first_desc"
	PendingAlbumRename    = "album_rename"
	PendingAlbumDesc      = "album_desc"
	PendingLinkDesc       = "link_desc"
	PendingLinkPassword   = "link_password"
	PendingLinkSlug       = "link_slug"
	PendingLinkExpiry     = "link_expiry"
)

const PendingInputTTL = 10 * time.Minute

type PendingInput struct {
	TgID            int64
	Kind            string
	BatchID         *int64
	PromptMessageID *int64
	ExpiresAt       int64
}

func (d *DB) SetPendingInput(ctx context.Context, p PendingInput) error {
	_, err := d.ExecContext(ctx,
		`INSERT INTO pending_input (tg_id, kind, batch_id, prompt_message_id, expires_at)
		 VALUES (?, ?, ?, ?, ?)
		 ON CONFLICT (tg_id) DO UPDATE SET
		   kind = excluded.kind,
		   batch_id = excluded.batch_id,
		   prompt_message_id = excluded.prompt_message_id,
		   expires_at = excluded.expires_at`,
		p.TgID, p.Kind, p.BatchID, p.PromptMessageID, p.ExpiresAt,
	)
	if err != nil {
		return fmt.Errorf("db: set pending input: %w", err)
	}
	return nil
}

func (d *DB) PendingInput(ctx context.Context, tgID int64, now time.Time) (PendingInput, bool, error) {
	var p PendingInput
	err := d.QueryRowContext(ctx,
		`SELECT tg_id, kind, batch_id, prompt_message_id, expires_at
		   FROM pending_input WHERE tg_id = ?`,
		tgID,
	).Scan(&p.TgID, &p.Kind, &p.BatchID, &p.PromptMessageID, &p.ExpiresAt)

	if errors.Is(err, sql.ErrNoRows) {
		return PendingInput{}, false, nil
	}
	if err != nil {
		return PendingInput{}, false, fmt.Errorf("db: get pending input: %w", err)
	}

	if p.ExpiresAt <= now.Unix() {
		if p.Kind == PendingSearch {
			return PendingInput{}, false, nil
		}
		if err := d.ClearPendingInput(ctx, tgID); err != nil {
			return PendingInput{}, false, err
		}
		return PendingInput{}, false, nil
	}
	return p, true, nil
}

func (d *DB) ClearPendingInput(ctx context.Context, tgID int64) error {
	if _, err := d.ExecContext(ctx, `DELETE FROM pending_input WHERE tg_id = ?`, tgID); err != nil {
		return fmt.Errorf("db: clear pending input: %w", err)
	}
	return nil
}

func (d *DB) TakeSearchPrompt(ctx context.Context, id int64, prompt int64) (bool, error) {
	res, err := d.ExecContext(ctx, `DELETE FROM pending_input WHERE tg_id=? AND kind=? AND prompt_message_id=?`, id, PendingSearch, prompt)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
func (d *DB) ExpiredSearchPrompts(ctx context.Context, now time.Time) ([]PendingInput, error) {
	rows, err := d.QueryContext(ctx, `SELECT tg_id,prompt_message_id FROM pending_input WHERE kind=? AND expires_at<=?`, PendingSearch, now.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []PendingInput
	for rows.Next() {
		var p PendingInput
		if err := rows.Scan(&p.TgID, &p.PromptMessageID); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
