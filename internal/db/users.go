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

	ImmichGeoWindowMinutes int
	GeoClusterRadiusM      int

	// empty means BOT_LANG
	Lang string

	ImmichUserID string
	AlbumCtx     string
	LinkCtx      string
	NotifySince  int64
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
		`INSERT OR IGNORE INTO users (tg_id, username, tracker_token, is_allowed, created_at, search_limit, map_provider)
		 VALUES (?, ?, ?, 0, ?, 20, ?)`,
		tgID, username, token, now, d.DefaultMap,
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
		        search_limit, geo_window_hours, tracker_window_minutes, lang,
		        immich_geo_window_minutes, geo_cluster_radius_m,
		        immich_user_id, album_ctx, link_ctx, notify_since
		   FROM users WHERE tg_id = ?`,
		tgID,
	).Scan(&u.TgID, &u.Username, &u.ImmichAPIKeyEnc, &u.ImmichUserName,
		&u.MapProvider, &u.TrackerToken, &u.IsAllowed, &u.CreatedAt,
		&u.LastAlbumID, &u.LastAlbumName, &u.LastAlbumAt,
		&u.LastCaption, &u.LastCaptionAt,

		&u.PeriodAlbumID, &u.PeriodAlbumName, &u.PeriodAlbumUntil, &u.SearchLimit,
		&u.GeoWindowHours, &u.TrackerWindowMinutes, &u.Lang,
		&u.ImmichGeoWindowMinutes, &u.GeoClusterRadiusM,
		&u.ImmichUserID, &u.AlbumCtx, &u.LinkCtx, &u.NotifySince)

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
		        search_limit, geo_window_hours, tracker_window_minutes, lang,
		        immich_geo_window_minutes, geo_cluster_radius_m,
		        immich_user_id, album_ctx, link_ctx, notify_since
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
			&u.GeoWindowHours, &u.TrackerWindowMinutes, &u.Lang,
			&u.ImmichGeoWindowMinutes, &u.GeoClusterRadiusM,
			&u.ImmichUserID, &u.AlbumCtx, &u.LinkCtx, &u.NotifySince); err != nil {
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

func (d *DB) SetImmichUserID(ctx context.Context, tgID int64, id string) error {
	if _, err := d.ExecContext(ctx, `UPDATE users SET immich_user_id = ? WHERE tg_id = ?`, id, tgID); err != nil {
		return fmt.Errorf("db: set immich user id: %w", err)
	}
	return nil
}

// link ctx belongs to the album, a new album resets it
func (d *DB) SetAlbumCtx(ctx context.Context, tgID int64, albumID string) error {
	if _, err := d.ExecContext(ctx,
		`UPDATE users SET album_ctx = ?, link_ctx = '' WHERE tg_id = ?`, albumID, tgID); err != nil {
		return fmt.Errorf("db: set album ctx: %w", err)
	}
	return nil
}

func (d *DB) SetLinkCtx(ctx context.Context, tgID int64, linkID string) error {
	if _, err := d.ExecContext(ctx, `UPDATE users SET link_ctx = ? WHERE tg_id = ?`, linkID, tgID); err != nil {
		return fmt.Errorf("db: set link ctx: %w", err)
	}
	return nil
}

func (d *DB) SetNotifySince(ctx context.Context, tgID, since int64) error {
	if _, err := d.ExecContext(ctx, `UPDATE users SET notify_since = ? WHERE tg_id = ?`, since, tgID); err != nil {
		return fmt.Errorf("db: set notify since: %w", err)
	}
	return nil
}

// true when the notification was not sent before
func (d *DB) MarkNotificationSent(ctx context.Context, tgID int64, id string, at int64) (bool, error) {
	res, err := d.ExecContext(ctx,
		`INSERT INTO sent_notifications (tg_id, id, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
		tgID, id, at)
	if err != nil {
		return false, fmt.Errorf("db: mark notification: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("db: mark notification rows: %w", err)
	}
	return n == 1, nil
}

func (d *DB) PruneSentNotifications(ctx context.Context, before int64) error {
	if _, err := d.ExecContext(ctx, `DELETE FROM sent_notifications WHERE created_at < ?`, before); err != nil {
		return fmt.Errorf("db: prune notifications: %w", err)
	}
	return nil
}

// a deleted album must not stay behind "same album", the period album or a card
func (d *DB) ForgetAlbum(ctx context.Context, albumID string) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("db: forget album: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmts := []string{
		`UPDATE users SET last_album_id = '', last_album_name = '', last_album_at = 0 WHERE last_album_id = ?`,
		`UPDATE users SET period_album_id = '', period_album_name = '', period_album_until = 0 WHERE period_album_id = ?`,
		`UPDATE users SET album_ctx = '', link_ctx = '' WHERE album_ctx = ?`,
		`UPDATE batches SET album_id = NULL, album_name = NULL WHERE album_id = ?`,
	}
	for _, q := range stmts {
		if _, err := tx.ExecContext(ctx, q, albumID); err != nil {
			return fmt.Errorf("db: forget album: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("db: forget album commit: %w", err)
	}
	return nil
}

// cards, the period album and "same album" keep the name for display
func (d *DB) RenameAlbum(ctx context.Context, albumID, name string) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("db: rename album: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	stmts := []string{
		`UPDATE users SET last_album_name = ? WHERE last_album_id = ?`,
		`UPDATE users SET period_album_name = ? WHERE period_album_id = ?`,
		`UPDATE batches SET album_name = ? WHERE album_id = ?`,
	}
	for _, q := range stmts {
		if _, err := tx.ExecContext(ctx, q, name, albumID); err != nil {
			return fmt.Errorf("db: rename album: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("db: rename album commit: %w", err)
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

func (d *DB) SetImmichGeoWindowMinutes(ctx context.Context, tgID int64, minutes int) error {
	_, err := d.ExecContext(ctx,
		`UPDATE users SET immich_geo_window_minutes = ? WHERE tg_id = ?`, minutes, tgID)
	if err != nil {
		return fmt.Errorf("db: set immich geo window: %w", err)
	}
	return nil
}

func (d *DB) SetGeoClusterRadius(ctx context.Context, tgID int64, meters int) error {
	_, err := d.ExecContext(ctx,
		`UPDATE users SET geo_cluster_radius_m = ? WHERE tg_id = ?`, meters, tgID)
	if err != nil {
		return fmt.Errorf("db: set geo cluster radius: %w", err)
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
