-- process flags like cloud_logged_out
CREATE TABLE meta (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

CREATE TABLE users (
    tg_id            INTEGER PRIMARY KEY,
    username         TEXT    NOT NULL DEFAULT '',
    immich_api_key   TEXT    NOT NULL DEFAULT '', -- aes-256-gcm, base64(nonce||ct)
    immich_user_name TEXT    NOT NULL DEFAULT '',
    tracker_token    TEXT    NOT NULL UNIQUE,
    is_allowed       INTEGER NOT NULL DEFAULT 0,
    created_at       INTEGER NOT NULL,
    map_provider     TEXT    NOT NULL DEFAULT 'osm', -- osm | google | yandex
    -- empty means BOT_LANG
    lang             TEXT    NOT NULL DEFAULT '',
    -- "same album" button, lives 24 h
    last_album_id    TEXT    NOT NULL DEFAULT '',
    last_album_name  TEXT    NOT NULL DEFAULT '',
    last_album_at    INTEGER NOT NULL DEFAULT 0,
    last_caption     TEXT    NOT NULL DEFAULT '',
    last_caption_at  INTEGER NOT NULL DEFAULT 0,
    -- uploads go to this album until period_album_until
    period_album_id    TEXT    NOT NULL DEFAULT '',
    period_album_name  TEXT    NOT NULL DEFAULT '',
    period_album_until INTEGER NOT NULL DEFAULT 0,
    search_limit     INTEGER NOT NULL DEFAULT 20,
    -- 0 means the env default
    tracker_window_minutes INTEGER NOT NULL DEFAULT 0,
    geo_window_hours       INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE invites (
    token      TEXT PRIMARY KEY,
    created_by INTEGER NOT NULL,
    used_by    INTEGER,
    expires_at INTEGER NOT NULL
);
CREATE INDEX idx_invites_expires ON invites (expires_at);

-- tracker points and telegram locations
CREATE TABLE locations (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    tg_id           INTEGER NOT NULL,
    source          TEXT    NOT NULL CHECK (source IN ('traccar', 'owntracks', 'telegram')),
    timestamp       INTEGER NOT NULL, -- utc seconds
    local_timestamp INTEGER NOT NULL, -- timestamp plus the zone offset at the point
    tz_name         TEXT    NOT NULL,
    lat             REAL    NOT NULL,
    lon             REAL    NOT NULL,
    accuracy        REAL,
    -- raw tracker fields, only for the /gpx export
    altitude        REAL,
    speed           REAL, -- km/h
    attrs           TEXT    NOT NULL DEFAULT '',
    UNIQUE (tg_id, source, timestamp)
);
CREATE INDEX idx_locations_user_utc   ON locations (tg_id, timestamp);
CREATE INDEX idx_locations_user_local ON locations (tg_id, local_timestamp);

-- one batch is one card: a single file or a media group
CREATE TABLE batches (
    batch_id              INTEGER PRIMARY KEY AUTOINCREMENT,
    tg_id                 INTEGER NOT NULL,
    forward_sender_tg_id  INTEGER,
    forward_sender_name   TEXT,
    media_group_id        TEXT UNIQUE,
    chat_id               INTEGER NOT NULL,
    card_message_id       INTEGER,
    map_message_id        INTEGER,
    target_timestamp      INTEGER NOT NULL,
    naive_exif_local      TEXT,
    timezone              TEXT    NOT NULL,
    date_source           TEXT    NOT NULL,
    lat                   REAL,
    lon                   REAL,
    -- geo source as data, the card text is built in the reader's language
    geo_kind              TEXT    NOT NULL DEFAULT '', -- exif | tracker | neighbor | conflict | manual
    geo_sender            INTEGER NOT NULL DEFAULT 0,
    geo_diff              INTEGER NOT NULL DEFAULT 0, -- capture time minus the point or neighbour time
    geo_chain             TEXT    NOT NULL DEFAULT '', -- seconds between inherited hops
    geo_root              TEXT    NOT NULL DEFAULT '', -- where the first hop got its geo
    suggested_caption     TEXT,
    applied_description   TEXT,
    album_id              TEXT,
    album_name            TEXT,
    manual_date_override  INTEGER NOT NULL DEFAULT 0,
    manual_geo_override   INTEGER NOT NULL DEFAULT 0,
    photos_count          INTEGER NOT NULL DEFAULT 0,
    videos_count          INTEGER NOT NULL DEFAULT 0,
    duplicates_count      INTEGER NOT NULL DEFAULT 0,
    failed_count          INTEGER NOT NULL DEFAULT 0,
    -- message time, target_timestamp gets overwritten by exif
    source_sent_at        INTEGER NOT NULL DEFAULT 0,
    geo_exif_count        INTEGER NOT NULL DEFAULT 0,
    geo_other_count       INTEGER NOT NULL DEFAULT 0,
    date_exif_count       INTEGER NOT NULL DEFAULT 0,
    date_other_count      INTEGER NOT NULL DEFAULT 0,
    status                TEXT    NOT NULL CHECK (status IN ('collecting', 'completed', 'failed', 'deleted')),
    last_activity_at      INTEGER NOT NULL
);
CREATE INDEX idx_batches_user_time ON batches (tg_id, target_timestamp);
CREATE INDEX idx_batches_status    ON batches (status);
CREATE INDEX idx_batches_geo       ON batches (target_timestamp) WHERE lat IS NOT NULL;

CREATE TABLE batch_assets (
    id               INTEGER PRIMARY KEY AUTOINCREMENT,
    batch_id         INTEGER NOT NULL REFERENCES batches (batch_id) ON DELETE CASCADE,
    file_unique_id   TEXT    NOT NULL,
    kind             TEXT    NOT NULL CHECK (kind IN ('photo', 'video')),
    immich_asset_id  TEXT,
    is_duplicate     INTEGER NOT NULL DEFAULT 0,
    status           TEXT    NOT NULL CHECK (status IN ('ok', 'failed')),
    error            TEXT,
    -- enough to fetch the file again on retry, empty for files from an archive
    file_id          TEXT    NOT NULL DEFAULT '',
    file_name        TEXT    NOT NULL DEFAULT '',
    mime             TEXT    NOT NULL DEFAULT '',
    -- exif | other, empty when the file has no geo
    geo_origin       TEXT    NOT NULL DEFAULT '',
    date_origin      TEXT    NOT NULL DEFAULT '',
    UNIQUE (batch_id, file_unique_id)
);
CREATE INDEX idx_batch_assets_batch ON batch_assets (batch_id);

-- what the next text message of the user means: date, geo, description, album, api key
CREATE TABLE pending_input (
    tg_id             INTEGER PRIMARY KEY,
    kind              TEXT    NOT NULL,
    batch_id          INTEGER REFERENCES batches (batch_id) ON DELETE CASCADE,
    prompt_message_id INTEGER,
    expires_at        INTEGER NOT NULL
);

-- telegram file_id of an immich asset preview for /search results
CREATE TABLE asset_files (
    asset_id   TEXT PRIMARY KEY,
    file_id    TEXT NOT NULL,
    updated_at INTEGER NOT NULL
);
