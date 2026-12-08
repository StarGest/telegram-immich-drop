package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const (
	SourceTraccar   = "traccar"
	SourceOwnTracks = "owntracks"
	SourceTelegram  = "telegram"
)

type Location struct {
	ID             int64
	TgID           int64
	Source         string
	Timestamp      int64
	LocalTimestamp int64
	TzName         string
	Lat            float64
	Lon            float64
	Accuracy       *float64
	Altitude       *float64
	// km/h
	Speed *float64
	Attrs string
}

func (d *DB) UserIDByTrackerToken(ctx context.Context, token string) (int64, bool, error) {
	var tgID int64
	err := d.QueryRowContext(ctx,
		`SELECT tg_id FROM users WHERE tracker_token = ? AND is_allowed = 1`,
		token,
	).Scan(&tgID)

	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("db: tracker token: %w", err)
	}
	return tgID, true, nil
}

func (d *DB) InsertLocation(ctx context.Context, loc Location) (bool, error) {
	res, err := d.ExecContext(ctx,
		`INSERT OR IGNORE INTO locations
			(tg_id, source, timestamp, local_timestamp, tz_name, lat, lon, accuracy, altitude, speed, attrs)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		loc.TgID, loc.Source, loc.Timestamp, loc.LocalTimestamp, loc.TzName, loc.Lat, loc.Lon, loc.Accuracy,
		loc.Altitude, loc.Speed, loc.Attrs,
	)
	if err != nil {
		return false, fmt.Errorf("db: insert location: %w", err)
	}

	affected, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("db: insert location rows: %w", err)
	}
	return affected > 0, nil
}

func (d *DB) PurgeLocations(ctx context.Context, cutoff int64) (int64, error) {
	res, err := d.ExecContext(ctx, `DELETE FROM locations WHERE timestamp < ?`, cutoff)
	if err != nil {
		return 0, fmt.Errorf("db: purge locations: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("db: purge locations rows: %w", err)
	}
	return affected, nil
}

func (d *DB) DeleteUserLocations(ctx context.Context, tgID int64) (int64, error) {
	res, err := d.ExecContext(ctx, `DELETE FROM locations WHERE tg_id = ?`, tgID)
	if err != nil {
		return 0, fmt.Errorf("db: delete user locations: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return 0, fmt.Errorf("db: delete user locations rows: %w", err)
	}
	return affected, nil
}

func (d *DB) LastLocation(ctx context.Context, tgID int64) (Location, bool, error) {
	var loc Location
	err := d.QueryRowContext(ctx,
		`SELECT id, tg_id, source, timestamp, local_timestamp, tz_name, lat, lon, accuracy
		   FROM locations
		  WHERE tg_id = ?
		  ORDER BY timestamp DESC
		  LIMIT 1`,
		tgID,
	).Scan(&loc.ID, &loc.TgID, &loc.Source, &loc.Timestamp, &loc.LocalTimestamp,
		&loc.TzName, &loc.Lat, &loc.Lon, &loc.Accuracy)

	if errors.Is(err, sql.ErrNoRows) {
		return Location{}, false, nil
	}
	if err != nil {
		return Location{}, false, fmt.Errorf("db: last location: %w", err)
	}
	return loc, true, nil
}

func (d *DB) LocationsBetween(ctx context.Context, tgID, from, to int64, limit int) ([]Location, error) {
	rows, err := d.QueryContext(ctx,
		`SELECT id, tg_id, source, timestamp, local_timestamp, tz_name, lat, lon, accuracy, altitude, speed, attrs
		   FROM locations
		  WHERE tg_id = ? AND timestamp >= ? AND timestamp <= ?
		  ORDER BY timestamp, id
		  LIMIT ?`,
		tgID, from, to, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("db: locations between: %w", err)
	}
	defer func() { _ = rows.Close() }()

	var out []Location
	for rows.Next() {
		var loc Location
		if err := rows.Scan(&loc.ID, &loc.TgID, &loc.Source, &loc.Timestamp, &loc.LocalTimestamp,
			&loc.TzName, &loc.Lat, &loc.Lon, &loc.Accuracy, &loc.Altitude, &loc.Speed, &loc.Attrs); err != nil {
			return nil, fmt.Errorf("db: scan location: %w", err)
		}
		out = append(out, loc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("db: locations between rows: %w", err)
	}
	return out, nil
}
