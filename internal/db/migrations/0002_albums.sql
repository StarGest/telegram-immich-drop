-- immich user id tells which albums the user owns
ALTER TABLE users ADD COLUMN immich_user_id TEXT NOT NULL DEFAULT '';
-- album and shared link open in the manager, callback data has no room for two uuids
ALTER TABLE users ADD COLUMN album_ctx TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN link_ctx  TEXT NOT NULL DEFAULT '';
-- immich notifications older than this are not forwarded, 0 until the first poll
ALTER TABLE users ADD COLUMN notify_since INTEGER NOT NULL DEFAULT 0;

CREATE TABLE sent_notifications (
    tg_id      INTEGER NOT NULL,
    id         TEXT    NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (tg_id, id)
);
