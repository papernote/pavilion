-- No foreign keys, because an entry outlives the accounts it names and keeps their events readable.
CREATE TABLE account_deletions (
    id                INTEGER PRIMARY KEY,
    user_id           TEXT NOT NULL,
    username          TEXT NOT NULL,
    scheduled_by      TEXT NOT NULL,
    scheduled_by_name TEXT NOT NULL,
    scheduled_at      INTEGER NOT NULL,
    due_at            INTEGER NOT NULL,
    started_at        INTEGER, -- set once nothing can be cancelled any more
    cancelled_at      INTEGER,
    finished_at       INTEGER
) STRICT;
CREATE UNIQUE INDEX account_deletions_user ON account_deletions(user_id) WHERE cancelled_at IS NULL;
CREATE INDEX account_deletions_scheduled ON account_deletions(scheduled_at);
