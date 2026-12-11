package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const (
	BatchCollecting = "collecting"
	BatchCompleted  = "completed"
	BatchFailed     = "failed"
	BatchDeleted    = "deleted"
)

const (
	AssetPhoto = "photo"
	AssetVideo = "video"
)

const (
	AssetOK     = "ok"
	AssetFailed = "failed"
)

const (
	OriginExif  = "exif"
	OriginOther = "other"
)

type Batch struct {
	BatchID           int64
	TgID              int64
	ForwardSenderTgID *int64
	ForwardSenderName *string
	MediaGroupID      *string
	ChatID            int64
	CardMessageID     *int64
	MapMessageID      *int64
	TargetTimestamp   int64
	SourceSentAt      int64

	NaiveExifLocal *string
	Timezone       string
	DateSource     string
	Lat            *float64
	Lon            *float64
	GeoKind        string
	GeoSender      bool
	// capture time minus the tracker point or neighbour time, seconds
	GeoDiff            int64
	GeoChain           string
	GeoRoot            string
	SuggestedCaption   *string
	AppliedDescription *string
	AlbumID            *string
	AlbumName          *string
	ManualDateOverride bool
	ManualGeoOverride  bool
	// geo was picked from the regeo list, files with own gps stay as they are
	GeoConfirmed    bool
	PhotosCount     int
	VideosCount     int
	DuplicatesCount int
	FailedCount     int
	GeoExifCount    int
	GeoOtherCount   int
	DateExifCount   int
	DateOtherCount  int
	Status          string
	LastActivityAt  int64
}

type BatchAsset struct {
	ID            int64
	BatchID       int64
	FileUniqueID  string
	FileID        string
	FileName      string
	MIME          string
	Kind          string
	ImmichAssetID *string
	IsDuplicate   bool
	GeoOrigin     string
	DateOrigin    string
	Status        string
	Error         *string
}

const batchColumns = `batch_id, tg_id, forward_sender_tg_id, forward_sender_name, media_group_id,
	chat_id, card_message_id, map_message_id, target_timestamp, naive_exif_local, timezone,
	date_source, lat, lon, suggested_caption, applied_description,
	album_id, album_name, manual_date_override, manual_geo_override,
	photos_count, videos_count, duplicates_count, failed_count, status, last_activity_at,
	source_sent_at, geo_exif_count, geo_other_count, date_exif_count, date_other_count,
	geo_chain, geo_root, geo_kind, geo_sender, geo_diff, geo_confirmed`

type scanner interface {
	Scan(dest ...any) error
}

func scanBatch(row scanner) (Batch, error) {
	var (
		b                 Batch
		mediaGroupID      sql.NullString
		cardMessageID     sql.NullInt64
		mapMessageID      sql.NullInt64
		forwardSenderID   sql.NullInt64
		forwardSenderName sql.NullString
		naiveExifLocal    sql.NullString
		lat, lon          sql.NullFloat64
		suggestedCaption  sql.NullString
		appliedDesc       sql.NullString
		albumID           sql.NullString
		albumName         sql.NullString
	)

	err := row.Scan(
		&b.BatchID, &b.TgID, &forwardSenderID, &forwardSenderName, &mediaGroupID,
		&b.ChatID, &cardMessageID, &mapMessageID, &b.TargetTimestamp, &naiveExifLocal, &b.Timezone,
		&b.DateSource, &lat, &lon, &suggestedCaption, &appliedDesc,
		&albumID, &albumName, &b.ManualDateOverride, &b.ManualGeoOverride,
		&b.PhotosCount, &b.VideosCount, &b.DuplicatesCount, &b.FailedCount, &b.Status, &b.LastActivityAt,
		&b.SourceSentAt, &b.GeoExifCount, &b.GeoOtherCount, &b.DateExifCount, &b.DateOtherCount,
		&b.GeoChain, &b.GeoRoot, &b.GeoKind, &b.GeoSender, &b.GeoDiff, &b.GeoConfirmed,
	)
	if err != nil {
		return Batch{}, err
	}

	b.ForwardSenderTgID = nullIntPtr(forwardSenderID)
	b.ForwardSenderName = nullStringPtr(forwardSenderName)
	b.MediaGroupID = nullStringPtr(mediaGroupID)
	b.CardMessageID = nullIntPtr(cardMessageID)
	b.MapMessageID = nullIntPtr(mapMessageID)
	b.NaiveExifLocal = nullStringPtr(naiveExifLocal)
	b.Lat = nullFloatPtr(lat)
	b.Lon = nullFloatPtr(lon)
	b.SuggestedCaption = nullStringPtr(suggestedCaption)
	b.AppliedDescription = nullStringPtr(appliedDesc)
	b.AlbumID = nullStringPtr(albumID)
	b.AlbumName = nullStringPtr(albumName)

	return b, nil
}

func nullStringPtr(v sql.NullString) *string {
	if !v.Valid {
		return nil
	}
	s := v.String
	return &s
}

func nullIntPtr(v sql.NullInt64) *int64 {
	if !v.Valid {
		return nil
	}
	n := v.Int64
	return &n
}

func nullFloatPtr(v sql.NullFloat64) *float64 {
	if !v.Valid {
		return nil
	}
	f := v.Float64
	return &f
}

func (d *DB) CreateBatchIfAbsent(ctx context.Context, b Batch) (Batch, bool, error) {
	res, err := d.ExecContext(ctx,
		`INSERT INTO batches
			(tg_id, forward_sender_tg_id, forward_sender_name, media_group_id, chat_id,
			 target_timestamp, naive_exif_local, timezone, date_source, lat, lon,
			 geo_chain, geo_root, geo_kind, geo_sender, geo_diff,
			 suggested_caption, applied_description, album_id, album_name,
			 manual_date_override, manual_geo_override, status, last_activity_at, source_sent_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (media_group_id) DO NOTHING`,
		b.TgID, b.ForwardSenderTgID, b.ForwardSenderName, b.MediaGroupID, b.ChatID,
		b.TargetTimestamp, b.NaiveExifLocal, b.Timezone, b.DateSource, b.Lat, b.Lon,
		b.GeoChain, b.GeoRoot, b.GeoKind, b.GeoSender, b.GeoDiff,
		b.SuggestedCaption, b.AppliedDescription, b.AlbumID, b.AlbumName,
		b.ManualDateOverride, b.ManualGeoOverride, b.Status, b.LastActivityAt, b.SourceSentAt,
	)
	if err != nil {
		return Batch{}, false, fmt.Errorf("db: create batch: %w", err)
	}

	created, err := res.RowsAffected()
	if err != nil {
		return Batch{}, false, fmt.Errorf("db: create batch rows: %w", err)
	}

	var saved Batch
	if b.MediaGroupID != nil {
		saved, err = d.batchBy(ctx, `SELECT `+batchColumns+` FROM batches WHERE media_group_id = ?`, *b.MediaGroupID)
	} else {
		id, idErr := res.LastInsertId()
		if idErr != nil {
			return Batch{}, false, fmt.Errorf("db: batch last insert id: %w", idErr)
		}
		saved, err = d.batchBy(ctx, `SELECT `+batchColumns+` FROM batches WHERE batch_id = ?`, id)
	}
	if err != nil {
		return Batch{}, false, err
	}
	return saved, created == 1, nil
}

func (d *DB) BatchByID(ctx context.Context, id int64) (Batch, bool, error) {
	b, err := d.batchBy(ctx, `SELECT `+batchColumns+` FROM batches WHERE batch_id = ?`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Batch{}, false, nil
	}
	if err != nil {
		return Batch{}, false, err
	}
	return b, true, nil
}

func (d *DB) BatchByMediaGroup(ctx context.Context, mediaGroupID string) (Batch, bool, error) {
	b, err := d.batchBy(ctx, `SELECT `+batchColumns+` FROM batches WHERE media_group_id = ?`, mediaGroupID)
	if errors.Is(err, sql.ErrNoRows) {
		return Batch{}, false, nil
	}
	if err != nil {
		return Batch{}, false, err
	}
	return b, true, nil
}

func (d *DB) batchBy(ctx context.Context, query string, args ...any) (Batch, error) {
	b, err := scanBatch(d.QueryRowContext(ctx, query, args...))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return Batch{}, sql.ErrNoRows
		}
		return Batch{}, fmt.Errorf("db: get batch: %w", err)
	}
	return b, nil
}

func (d *DB) SaveBatch(ctx context.Context, b Batch) error {
	_, err := d.ExecContext(ctx,
		`UPDATE batches SET
			forward_sender_tg_id = ?, forward_sender_name = ?,
			card_message_id = ?, map_message_id = ?, target_timestamp = ?,
			naive_exif_local = ?, timezone = ?, date_source = ?,
			lat = ?, lon = ?, geo_chain = ?, geo_root = ?,
			geo_kind = ?, geo_sender = ?, geo_diff = ?,
			suggested_caption = ?, applied_description = ?,
			album_id = ?, album_name = ?,
			manual_date_override = ?, manual_geo_override = ?, geo_confirmed = ?,
			photos_count = ?, videos_count = ?, duplicates_count = ?,
			geo_exif_count = ?, geo_other_count = ?, date_exif_count = ?, date_other_count = ?,
			status = ?, last_activity_at = ?
		 WHERE batch_id = ?`,
		b.ForwardSenderTgID, b.ForwardSenderName,
		b.CardMessageID, b.MapMessageID, b.TargetTimestamp,
		b.NaiveExifLocal, b.Timezone, b.DateSource,
		b.Lat, b.Lon, b.GeoChain, b.GeoRoot,
		b.GeoKind, b.GeoSender, b.GeoDiff,
		b.SuggestedCaption, b.AppliedDescription,
		b.AlbumID, b.AlbumName,
		b.ManualDateOverride, b.ManualGeoOverride, b.GeoConfirmed,
		b.PhotosCount, b.VideosCount, b.DuplicatesCount,
		b.GeoExifCount, b.GeoOtherCount, b.DateExifCount, b.DateOtherCount,
		b.Status, b.LastActivityAt,
		b.BatchID,
	)
	if err != nil {
		return fmt.Errorf("db: save batch: %w", err)
	}
	return nil
}

func (d *DB) LatestBatch(ctx context.Context, tgID int64) (Batch, bool, error) {
	b, err := d.batchBy(ctx,
		`SELECT `+batchColumns+` FROM batches
		  WHERE tg_id = ? AND status != ?
		  ORDER BY last_activity_at DESC LIMIT 1`,
		tgID, BatchDeleted,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Batch{}, false, nil
	}
	if err != nil {
		return Batch{}, false, err
	}
	return b, true, nil
}

func (d *DB) CollectingBatches(ctx context.Context) ([]Batch, error) {
	rows, err := d.QueryContext(ctx, `SELECT `+batchColumns+` FROM batches WHERE status = ?`, BatchCollecting)
	if err != nil {
		return nil, fmt.Errorf("db: collecting batches: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var batches []Batch
	for rows.Next() {
		b, err := scanBatch(rows)
		if err != nil {
			return nil, fmt.Errorf("db: scan batch: %w", err)
		}
		batches = append(batches, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: collecting batches rows: %w", err)
	}
	return batches, nil
}

func (d *DB) SaveAsset(ctx context.Context, a BatchAsset) error {
	_, err := d.ExecContext(ctx,
		`INSERT INTO batch_assets
			(batch_id, file_unique_id, file_id, file_name, mime, kind, immich_asset_id, is_duplicate,
			 geo_origin, date_origin, status, error)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT (batch_id, file_unique_id) DO UPDATE SET
		   file_id = excluded.file_id,
		   file_name = excluded.file_name,
		   mime = excluded.mime,
		   immich_asset_id = excluded.immich_asset_id,
		   is_duplicate = excluded.is_duplicate,
		   geo_origin = excluded.geo_origin,
		   date_origin = excluded.date_origin,
		   status = excluded.status,
		   error = excluded.error`,
		a.BatchID, a.FileUniqueID, a.FileID, a.FileName, a.MIME, a.Kind,
		a.ImmichAssetID, a.IsDuplicate, a.GeoOrigin, a.DateOrigin, a.Status, a.Error,
	)
	if err != nil {
		return fmt.Errorf("db: save asset: %w", err)
	}
	return nil
}

func (d *DB) FailedAssets(ctx context.Context, batchID int64) ([]BatchAsset, error) {
	rows, err := d.QueryContext(ctx,
		`SELECT id, batch_id, file_unique_id, file_id, file_name, mime, kind, status
		   FROM batch_assets
		  WHERE batch_id = ? AND status = ? AND file_id != ''
		  ORDER BY id`,
		batchID, AssetFailed,
	)
	if err != nil {
		return nil, fmt.Errorf("db: failed assets: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var assets []BatchAsset
	for rows.Next() {
		var a BatchAsset
		if err := rows.Scan(&a.ID, &a.BatchID, &a.FileUniqueID, &a.FileID,
			&a.FileName, &a.MIME, &a.Kind, &a.Status); err != nil {
			return nil, fmt.Errorf("db: scan failed asset: %w", err)
		}
		assets = append(assets, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: failed assets rows: %w", err)
	}
	return assets, nil
}

// rows without file_id come from inside an archive and cannot be fetched again on their own
func (d *DB) RetryableCount(ctx context.Context, batchID int64) (int, error) {
	var n int
	err := d.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM batch_assets WHERE batch_id = ? AND status = ? AND file_id != ''`,
		batchID, AssetFailed,
	).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("db: retryable count: %w", err)
	}
	return n, nil
}

func (d *DB) DeleteAsset(ctx context.Context, batchID int64, fileUniqueID string) error {
	_, err := d.ExecContext(ctx,
		`DELETE FROM batch_assets WHERE batch_id = ? AND file_unique_id = ?`,
		batchID, fileUniqueID,
	)
	if err != nil {
		return fmt.Errorf("db: delete asset: %w", err)
	}
	return nil
}

func (d *DB) AssetUploaded(ctx context.Context, batchID int64, fileUniqueID string) (bool, error) {
	var one int
	err := d.QueryRowContext(ctx,
		`SELECT 1 FROM batch_assets WHERE batch_id = ? AND file_unique_id = ? AND status = ?`,
		batchID, fileUniqueID, AssetOK,
	).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("db: asset uploaded: %w", err)
	}
	return true, nil
}

func (d *DB) AssetExists(ctx context.Context, batchID int64, fileUniqueID string) (bool, error) {
	var one int
	err := d.QueryRowContext(ctx,
		`SELECT 1 FROM batch_assets WHERE batch_id = ? AND file_unique_id = ?`,
		batchID, fileUniqueID,
	).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("db: asset exists: %w", err)
	}
	return true, nil
}

func (d *DB) AssetIDs(ctx context.Context, batchID int64) ([]string, error) {
	rows, err := d.QueryContext(ctx,
		`SELECT immich_asset_id FROM batch_assets
		  WHERE batch_id = ? AND immich_asset_id IS NOT NULL`,
		batchID,
	)
	if err != nil {
		return nil, fmt.Errorf("db: asset ids: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var ids []string
	for rows.Next() {
		var id sql.NullString
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("db: scan asset id: %w", err)
		}
		if id.Valid && id.String != "" {
			ids = append(ids, id.String)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: asset ids rows: %w", err)
	}
	return ids, nil
}

func (d *DB) RefreshCounters(ctx context.Context, batchID int64) error {
	_, err := d.ExecContext(ctx,
		`UPDATE batches SET
			photos_count = (SELECT COUNT(*) FROM batch_assets WHERE batch_id = ? AND kind = ?),
			videos_count = (SELECT COUNT(*) FROM batch_assets WHERE batch_id = ? AND kind = ?),
			duplicates_count = (SELECT COUNT(*) FROM batch_assets WHERE batch_id = ? AND is_duplicate = 1),
			failed_count = (SELECT COUNT(*) FROM batch_assets WHERE batch_id = ? AND status = ?),
			geo_exif_count = (SELECT COUNT(*) FROM batch_assets WHERE batch_id = ? AND geo_origin = ?),
			geo_other_count = (SELECT COUNT(*) FROM batch_assets WHERE batch_id = ? AND geo_origin = ?),
			date_exif_count = (SELECT COUNT(*) FROM batch_assets WHERE batch_id = ? AND date_origin = ?),
			date_other_count = (SELECT COUNT(*) FROM batch_assets WHERE batch_id = ? AND date_origin = ?)
		 WHERE batch_id = ?`,
		batchID, AssetPhoto, batchID, AssetVideo, batchID, batchID, AssetFailed,
		batchID, OriginExif, batchID, OriginOther,
		batchID, OriginExif, batchID, OriginOther,
		batchID,
	)
	if err != nil {
		return fmt.Errorf("db: refresh counters: %w", err)
	}
	return nil
}

func (d *DB) HasSuccessfulAssets(ctx context.Context, batchID int64) (bool, error) {
	var one int
	err := d.QueryRowContext(ctx,
		`SELECT 1 FROM batch_assets WHERE batch_id = ? AND status = ? LIMIT 1`,
		batchID, AssetOK,
	).Scan(&one)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("db: has successful assets: %w", err)
	}
	return true, nil
}

func (d *DB) NearestLocation(ctx context.Context, tgID int64, target, windowSec int64) (Location, bool, error) {
	var loc Location
	err := d.QueryRowContext(ctx,
		`SELECT id, tg_id, source, timestamp, local_timestamp, tz_name, lat, lon, accuracy
		   FROM locations
		  WHERE tg_id = ? AND timestamp BETWEEN ? AND ?
		  ORDER BY ABS(timestamp - ?)
		  LIMIT 1`,
		tgID, target-windowSec, target+windowSec, target,
	).Scan(&loc.ID, &loc.TgID, &loc.Source, &loc.Timestamp, &loc.LocalTimestamp,
		&loc.TzName, &loc.Lat, &loc.Lon, &loc.Accuracy)

	if errors.Is(err, sql.ErrNoRows) {
		return Location{}, false, nil
	}
	if err != nil {
		return Location{}, false, fmt.Errorf("db: nearest location: %w", err)
	}
	return loc, true, nil
}

func (d *DB) NearestLocationByLocal(ctx context.Context, tgID int64, targetLocal, windowSec int64) (Location, bool, error) {
	var loc Location
	err := d.QueryRowContext(ctx,
		`SELECT id, tg_id, source, timestamp, local_timestamp, tz_name, lat, lon, accuracy
		   FROM locations
		  WHERE tg_id = ? AND local_timestamp BETWEEN ? AND ?
		  ORDER BY ABS(local_timestamp - ?)
		  LIMIT 1`,
		tgID, targetLocal-windowSec, targetLocal+windowSec, targetLocal,
	).Scan(&loc.ID, &loc.TgID, &loc.Source, &loc.Timestamp, &loc.LocalTimestamp,
		&loc.TzName, &loc.Lat, &loc.Lon, &loc.Accuracy)

	if errors.Is(err, sql.ErrNoRows) {
		return Location{}, false, nil
	}
	if err != nil {
		return Location{}, false, fmt.Errorf("db: nearest location by local: %w", err)
	}
	return loc, true, nil
}

func (d *DB) NearestBatches(ctx context.Context, tgID int64, target, windowSec int64, excludeID int64, limit int) ([]Batch, error) {
	rows, err := d.QueryContext(ctx,
		`SELECT `+batchColumns+`
		   FROM batches
		  WHERE tg_id = ? AND status != ? AND lat IS NOT NULL AND lon IS NOT NULL
		    AND target_timestamp BETWEEN ? AND ?
		    AND batch_id != ?
		  ORDER BY ABS(target_timestamp - ?)
		  LIMIT ?`,
		tgID, BatchDeleted, target-windowSec, target+windowSec, excludeID, target, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("db: nearest batches: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Batch
	for rows.Next() {
		b, err := scanBatch(rows)
		if err != nil {
			return nil, fmt.Errorf("db: scan nearest batch: %w", err)
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: nearest batches rows: %w", err)
	}
	return out, nil
}

// what the bot knew about an asset it uploaded itself
type BotAsset struct {
	AssetID    string
	GeoOrigin  string
	DateOrigin string
	Lat, Lon   *float64
	TargetTS   int64
	ManualGeo  bool
	ManualDate bool
	// the place was picked from the regeo list
	GeoConfirmed bool
}

// first non-duplicate row per asset, duplicates never carry what the bot applied
func (d *DB) BotAssets(ctx context.Context, ids []string) (map[string]BotAsset, error) {
	out := make(map[string]BotAsset, len(ids))
	const chunk = 500
	for start := 0; start < len(ids); start += chunk {
		part := ids[start:min(start+chunk, len(ids))]
		marks := strings.TrimSuffix(strings.Repeat("?,", len(part)), ",")
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		rows, err := d.QueryContext(ctx,
			`SELECT a.immich_asset_id, a.geo_origin, a.date_origin, b.lat, b.lon,
			        b.target_timestamp, b.manual_geo_override, b.manual_date_override, b.geo_confirmed
			   FROM batch_assets a JOIN batches b ON b.batch_id = a.batch_id
			  WHERE a.is_duplicate = 0 AND a.immich_asset_id IN (`+marks+`)
			  ORDER BY a.id DESC`, args...)
		if err != nil {
			return nil, fmt.Errorf("db: bot assets: %w", err)
		}
		for rows.Next() {
			var (
				r        BotAsset
				lat, lon sql.NullFloat64
			)
			if err := rows.Scan(&r.AssetID, &r.GeoOrigin, &r.DateOrigin, &lat, &lon,
				&r.TargetTS, &r.ManualGeo, &r.ManualDate, &r.GeoConfirmed); err != nil {
				_ = rows.Close()
				return nil, fmt.Errorf("db: scan bot asset: %w", err)
			}
			r.Lat, r.Lon = nullFloatPtr(lat), nullFloatPtr(lon)
			out[r.AssetID] = r
		}
		err = rows.Err()
		_ = rows.Close()
		if err != nil {
			return nil, fmt.Errorf("db: bot assets rows: %w", err)
		}
	}
	return out, nil
}

// uploaded files of a batch, failed ones have no asset to patch
func (d *DB) BatchAssets(ctx context.Context, batchID int64) ([]BatchAsset, error) {
	rows, err := d.QueryContext(ctx,
		`SELECT id, batch_id, file_unique_id, immich_asset_id, is_duplicate, geo_origin, date_origin
		   FROM batch_assets
		  WHERE batch_id = ? AND immich_asset_id IS NOT NULL AND immich_asset_id != '' AND status = ?
		  ORDER BY id`, batchID, AssetOK)
	if err != nil {
		return nil, fmt.Errorf("db: batch assets: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []BatchAsset
	for rows.Next() {
		var (
			a  BatchAsset
			id sql.NullString
		)
		if err := rows.Scan(&a.ID, &a.BatchID, &a.FileUniqueID, &id, &a.IsDuplicate, &a.GeoOrigin, &a.DateOrigin); err != nil {
			return nil, fmt.Errorf("db: scan batch asset: %w", err)
		}
		a.ImmichAssetID = nullStringPtr(id)
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: batch assets rows: %w", err)
	}
	return out, nil
}
