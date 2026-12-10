-- people the user already saw in the queue and the hidden list, unseen ones come first next time
CREATE TABLE face_seen (
    tg_id     INTEGER NOT NULL,
    person_id TEXT    NOT NULL,
    seen_at   INTEGER NOT NULL,
    PRIMARY KEY (tg_id, person_id)
);
