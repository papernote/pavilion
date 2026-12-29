-- Every device brings the vault key sealed to itself, so none waits for an approval any more.
UPDATE sessions SET device_id = NULL WHERE device_id IN (SELECT id FROM devices WHERE status = 'pending');
UPDATE api_tokens SET device_id = NULL WHERE device_id IN (SELECT id FROM devices WHERE status = 'pending');

CREATE TABLE devices_new (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users(id),
    name         TEXT NOT NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('web', 'cli')),
    public_key   BLOB NOT NULL,
    secret_hash  BLOB,
    envelope     BLOB NOT NULL,
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    last_ip      TEXT NOT NULL DEFAULT ''
) STRICT;
INSERT INTO devices_new (id, user_id, name, kind, public_key, secret_hash, envelope, created_at, last_seen_at, last_ip)
    SELECT id, user_id, name, kind, public_key, secret_hash, envelope, created_at, last_seen_at, last_ip FROM devices WHERE status = 'approved';
DROP TABLE devices;
ALTER TABLE devices_new RENAME TO devices;
CREATE INDEX devices_user ON devices(user_id);

-- NULL while two-factor sign-in is off.
ALTER TABLE users ADD COLUMN totp_secret BLOB;
-- The last accepted time step, so that no code works twice.
ALTER TABLE users ADD COLUMN totp_last_step INTEGER NOT NULL DEFAULT 0;
