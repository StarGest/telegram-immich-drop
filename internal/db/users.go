package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/StarGest/telegram-immich-drop/internal/idgen"
)

type User struct {
	TgID            int64
	Username        string
	ImmichAPIKeyEnc string
	ImmichUserName  string
	MapProvider     string
	TrackerToken    string
	IsAllowed       bool
	CreatedAt       int64

	LastAlbumID   string
	LastAlbumName string
	LastAlbumAt   int64

	LastCaption   string
	LastCaptionAt int64

	PeriodAlbumID    string
	PeriodAlbumName  string
	PeriodAlbumUntil int64

	SearchLimit int

	GeoWindowHours int

	TrackerWindowMinutes int

	// empty means BOT_LANG
	Lang string
}

func (d *DB) EnsureUser(ctx context.Context, tgID int64, username string) (User, error) {
	if existing, ok, err := d.User(ctx, tgID); err != nil {
		return User{}, err
	} else if ok {
		if username != "" && existing.Username != username {
			if _, err := d.ExecContext(ctx, `UPDATE users SET username = ? WHERE tg_id = ?`, username, tgID); err != nil {
				return User{}, fmt.Errorf("db: update username: %w", err)
			}
			existing.Username = username
		}
		return existing, nil
	}

	token, err := idgen.UUIDv4()
	if err != nil {
		return User{}, err
	}

	now := time.Now().Unix()
	_, err = d.ExecContext(ctx,
		`INSERT OR IGNORE INTO users (tg_id, username, tracker_token, is_allowed, created_at, search_limit)
		 VALUES (?, ?, ?, 0, ?, 20)`,
		tgID, username, token, now,
	)
	if err != nil {
		return User{}, fmt.Errorf("db: insert user: %w", err)
	}

	user, ok, err := d.User(ctx, tgID)
	if err != nil {
		return User{}, err
	}
	if !ok {
		return User{}, errors.New("db: user not created")
	}
	return user, nil
}

func (d *DB) User(ctx context.Context, tgID int64) (User, bool, error) {
	var u User
	err := d.QueryRowContext(ctx,
		`SELECT tg_id, username, immich_api_key, immich_user_name, map_provider,
		        tracker_token, is_allowed, created_at,
		        last_album_id, last_album_name, last_album_at,
		        last_caption, last_caption_at,

		        period_album_id, period_album_name, period_album_until,
		        search_limit, geo_window_hours, tracker_window_minutes, lang
		   FROM users WHERE tg_id = ?`,
		tgID,
	).Scan(&u.TgID, &u.Username, &u.ImmichAPIKeyEnc, &u.ImmichUserName,
		&u.MapProvider, &u.TrackerToken, &u.IsAllowed, &u.CreatedAt,
		&u.LastAlbumID, &u.LastAlbumName, &u.LastAlbumAt,
		&u.LastCaption, &u.LastCaptionAt,

		&u.PeriodAlbumID, &u.PeriodAlbumName, &u.PeriodAlbumUntil, &u.SearchLimit,
		&u.GeoWindowHours, &u.TrackerWindowMinutes, &u.Lang)

	if errors.Is(err, sql.ErrNoRows) {
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, fmt.Errorf("db: get user: %w", err)
	}
	return u, true, nil
}

func (d *DB) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := d.QueryContext(ctx,
		`SELECT tg_id, username, immich_api_key, immich_user_name, map_provider,
		        tracker_token, is_allowed, created_at,
		        last_album_id, last_album_name, last_album_at,
		        last_caption, last_caption_at,

		        period_album_id, period_album_name, period_album_until,
		        search_limit, geo_window_hours, tracker_window_minutes, lang
		   FROM users ORDER BY created_at`,
	)
	if err != nil {
		return nil, fmt.Errorf("db: list users: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var users []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.TgID, &u.Username, &u.ImmichAPIKeyEnc, &u.ImmichUserName,
			&u.MapProvider, &u.TrackerToken, &u.IsAllowed, &u.CreatedAt,
			&u.LastAlbumID, &u.LastAlbumName, &u.LastAlbumAt,
			&u.LastCaption, &u.LastCaptionAt,

			&u.PeriodAlbumID, &u.PeriodAlbumName, &u.PeriodAlbumUntil, &u.SearchLimit,
			&u.GeoWindowHours, &u.TrackerWindowMinutes, &u.Lang); err != nil {
			return nil, fmt.Errorf("db: scan user: %w", err)
		}
		users = append(users, u)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: list users rows: %w", err)
	}
	return users, nil
}

func (d *DB) SetImmichKey(ctx context.Context, tgID int64, encryptedKey, immichUserName string) error {
	_, err := d.ExecContext(ctx,
		`UPDATE users SET immich_api_key = ?, immich_user_name = ? WHERE tg_id = ?`,
		encryptedKey, immichUserName, tgID,
	)
	if err != nil {
		return fmt.Errorf("db: set immich key: %w", err)
	}
	return nil
}

func (d *DB) SetMapProvider(ctx context.Context, tgID int64, provider string) error {
	_, err := d.ExecContext(ctx, `UPDATE users SET map_provider = ? WHERE tg_id = ?`, provider, tgID)
	if err != nil {
		return fmt.Errorf("db: set map provider: %w", err)
	}
	return nil
}

func (d *DB) SetLang(ctx context.Context, tgID int64, lang string) error {
	_, err := d.ExecContext(ctx, `UPDATE users SET lang = ? WHERE tg_id = ?`, lang, tgID)
	if err != nil {
		return fmt.Errorf("db: set lang: %w", err)
	}
	return nil
}

func (d *DB) SetLastAlbum(ctx context.Context, tgID int64, albumID, albumName string, at int64) error {
	_, err := d.ExecContext(ctx,
		`UPDATE users SET last_album_id = ?, last_album_name = ?, last_album_at = ? WHERE tg_id = ?`,
		albumID, albumName, at, tgID,
	)
	if err != nil {
		return fmt.Errorf("db: set last album: %w", err)
	}
	return nil
}

func (d *DB) SetLastCaption(ctx context.Context, tgID int64, caption string, at int64) error {
	_, err := d.ExecContext(ctx,
		`UPDATE users SET last_caption = ?, last_caption_at = ? WHERE tg_id = ?`,
		caption, at, tgID,
	)
	if err != nil {
		return fmt.Errorf("db: set last caption: %w", err)
	}
	return nil
}

func (d *DB) SetAllowed(ctx context.Context, tgID int64, allowed bool) error {
	_, err := d.ExecContext(ctx, `UPDATE users SET is_allowed = ? WHERE tg_id = ?`, boolToInt(allowed), tgID)
	if err != nil {
		return fmt.Errorf("db: set allowed: %w", err)
	}
	return nil
}

func (d *DB) AdminAllowed(ctx context.Context, adminIDs []int64) error {
	for _, id := range adminIDs {
		user, ok, err := d.User(ctx, id)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if !user.IsAllowed {
			if err := d.SetAllowed(ctx, id, true); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *DB) RotateTrackerToken(ctx context.Context, tgID int64) (string, error) {
	token, err := idgen.UUIDv4()
	if err != nil {
		return "", err
	}
	if _, err := d.ExecContext(ctx, `UPDATE users SET tracker_token = ? WHERE tg_id = ?`, token, tgID); err != nil {
		return "", fmt.Errorf("db: rotate token: %w", err)
	}
	return token, nil
}

func (d *DB) CreateInvite(ctx context.Context, token string, createdBy int64, expiresAt int64) error {
	_, err := d.ExecContext(ctx,
		`INSERT INTO invites (token, created_by, expires_at) VALUES (?, ?, ?)`,
		token, createdBy, expiresAt,
	)
	if err != nil {
		return fmt.Errorf("db: create invite: %w", err)
	}
	return nil
}

func (d *DB) UseInvite(ctx context.Context, token string, tgID int64, now int64) (bool, error) {
	res, err := d.ExecContext(ctx,
		`UPDATE invites SET used_by = ?
		  WHERE token = ? AND used_by IS NULL AND expires_at > ?`,
		tgID, token, now,
	)
	if err != nil {
		return false, fmt.Errorf("db: use invite: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("db: use invite rows: %w", err)
	}
	return affected == 1, nil
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func (d *DB) SetTrackerWindowMinutes(ctx context.Context, tgID int64, minutes int) error {
	_, err := d.ExecContext(ctx,
		`UPDATE users SET tracker_window_minutes = ? WHERE tg_id = ?`, minutes, tgID)
	if err != nil {
		return fmt.Errorf("db: set tracker window: %w", err)
	}
	return nil
}

func (d *DB) SetGeoWindowHours(ctx context.Context, tgID int64, hours int) error {
	_, err := d.ExecContext(ctx,
		`UPDATE users SET geo_window_hours = ? WHERE tg_id = ?`, hours, tgID)
	if err != nil {
		return fmt.Errorf("db: set geo window: %w", err)
	}
	return nil
}

func (d *DB) SetSearchLimit(ctx context.Context, tgID int64, limit int) error {
	_, err := d.ExecContext(ctx, `UPDATE users SET search_limit = ? WHERE tg_id = ?`, limit, tgID)
	if err != nil {
		return fmt.Errorf("db: set search limit: %w", err)
	}
	return nil
}

func (d *DB) SetPeriodAlbum(ctx context.Context, tgID int64, albumID, albumName string, until int64) error {
	_, err := d.ExecContext(ctx,
		`UPDATE users SET period_album_id = ?, period_album_name = ?, period_album_until = ? WHERE tg_id = ?`,
		albumID, albumName, until, tgID,
	)
	if err != nil {
		return fmt.Errorf("db: set period album: %w", err)
	}
	return nil
}
