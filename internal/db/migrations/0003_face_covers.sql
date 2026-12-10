-- immich does not say which asset is a person cover, remember what the bot has set
CREATE TABLE face_covers (
    person_id TEXT PRIMARY KEY,
    asset_id  TEXT NOT NULL
);
