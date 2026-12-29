CREATE TABLE settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
) STRICT;
-- Pairs this database with the marker file in storage_path.
INSERT INTO settings VALUES ('instance_id', lower(hex(randomblob(16))));

CREATE TABLE users (
    id                       TEXT PRIMARY KEY,
    username                 TEXT NOT NULL COLLATE NOCASE UNIQUE,
    role                     TEXT NOT NULL CHECK (role IN ('admin', 'user')),
    disabled                 INTEGER NOT NULL DEFAULT 0,
    quota_bytes              INTEGER NOT NULL DEFAULT 0,
    used_bytes               INTEGER NOT NULL DEFAULT 0,
    node_count               INTEGER NOT NULL DEFAULT 0,
    kdf                      TEXT NOT NULL,
    auth_hash                TEXT NOT NULL,
    recovery_hash            BLOB NOT NULL,
    vault_version            INTEGER NOT NULL DEFAULT 1,
    vault_password_envelope  BLOB NOT NULL,
    vault_recovery_envelope  BLOB NOT NULL,
    account_public_key       BLOB NOT NULL,
    account_private_envelope BLOB NOT NULL,
    created_at               INTEGER NOT NULL,
    last_login_at            INTEGER
) STRICT;

CREATE TABLE invites (
    id         TEXT PRIMARY KEY,
    code_hash  BLOB NOT NULL UNIQUE,
    created_by TEXT NOT NULL REFERENCES users(id),
    created_at INTEGER NOT NULL,
    expires_at INTEGER,
    used_by    TEXT REFERENCES users(id)
) STRICT;

CREATE TABLE devices (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users(id),
    name         TEXT NOT NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('web', 'cli')),
    status       TEXT NOT NULL CHECK (status IN ('pending', 'approved')),
    public_key   BLOB NOT NULL,
    secret_hash  BLOB,
    envelope     BLOB,
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    last_ip      TEXT NOT NULL DEFAULT '',
    expires_at   INTEGER, -- only until the first approval
    CHECK (status = 'pending' OR envelope IS NOT NULL)
) STRICT;
CREATE INDEX devices_user ON devices(user_id);

CREATE TABLE sessions (
    id           TEXT PRIMARY KEY,
    token_hash   BLOB NOT NULL UNIQUE,
    csrf_token   TEXT NOT NULL,
    user_id      TEXT NOT NULL REFERENCES users(id),
    device_id    TEXT REFERENCES devices(id) ON DELETE CASCADE,
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL,
    ip           TEXT NOT NULL,
    user_agent   TEXT NOT NULL
) STRICT;
CREATE INDEX sessions_user ON sessions(user_id);

CREATE TABLE recovery_tokens (
    token_hash BLOB PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id),
    expires_at INTEGER NOT NULL
) STRICT;
CREATE INDEX recovery_tokens_user ON recovery_tokens(user_id);

CREATE TABLE passkeys (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users(id),
    name         TEXT NOT NULL,
    credential   TEXT NOT NULL,
    created_at   INTEGER NOT NULL,
    last_used_at INTEGER
) STRICT;
CREATE INDEX passkeys_user ON passkeys(user_id);

CREATE TABLE contents (
    id             TEXT PRIMARY KEY,
    user_id        TEXT NOT NULL REFERENCES users(id),
    encrypted_size INTEGER NOT NULL,
    chunk_size     INTEGER NOT NULL,
    chunk_count    INTEGER NOT NULL,
    created_at     INTEGER NOT NULL
) STRICT;
CREATE INDEX contents_user ON contents(user_id);

-- Contents that a user deleted and whose files may still be on disk.
CREATE TABLE released_contents (
    id          TEXT PRIMARY KEY,
    -- Modification time of the object in nanoseconds, or 0 when it could not be read.
    object_time INTEGER NOT NULL
) STRICT, WITHOUT ROWID;

CREATE TABLE nodes (
    id                   TEXT PRIMARY KEY,
    user_id              TEXT NOT NULL REFERENCES users(id),
    parent_id            TEXT REFERENCES nodes(id),
    kind                 TEXT NOT NULL CHECK (kind IN ('file', 'folder')),
    key_envelope         BLOB NOT NULL,
    meta_envelope        BLOB NOT NULL,
    content_id           TEXT REFERENCES contents(id),
    content_key_envelope BLOB,
    manifest_envelope    BLOB,
    starred              INTEGER NOT NULL DEFAULT 0,
    revision             INTEGER NOT NULL DEFAULT 1,
    created_at           INTEGER NOT NULL,
    updated_at           INTEGER NOT NULL,
    trashed_at           INTEGER,
    CHECK ((kind = 'folder' AND content_id IS NULL)
        OR (kind = 'file' AND content_id IS NOT NULL AND content_key_envelope IS NOT NULL AND manifest_envelope IS NOT NULL))
) STRICT;
CREATE INDEX nodes_parent ON nodes(user_id, parent_id);
CREATE INDEX nodes_parent_fk ON nodes(parent_id);
CREATE INDEX nodes_updated ON nodes(user_id, updated_at);
CREATE INDEX nodes_content ON nodes(content_id);

CREATE TABLE uploads (
    content_id     TEXT PRIMARY KEY,
    user_id        TEXT NOT NULL REFERENCES users(id),
    node_id        TEXT NOT NULL,
    parent_id      TEXT,
    chunk_size     INTEGER NOT NULL,
    chunk_count    INTEGER NOT NULL,
    encrypted_size INTEGER NOT NULL,
    created_at     INTEGER NOT NULL,
    expires_at     INTEGER NOT NULL
) STRICT;
CREATE INDEX uploads_user ON uploads(user_id);

CREATE TABLE upload_chunks (
    content_id TEXT NOT NULL REFERENCES uploads(content_id) ON DELETE CASCADE,
    idx        INTEGER NOT NULL,
    size       INTEGER NOT NULL,
    sha256     BLOB NOT NULL,
    PRIMARY KEY (content_id, idx)
) STRICT, WITHOUT ROWID;

CREATE TABLE shares (
    id           TEXT PRIMARY KEY,
    owner_id     TEXT NOT NULL REFERENCES users(id),
    node_id      TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    type         TEXT NOT NULL CHECK (type IN ('user', 'link')),
    recipient_id TEXT REFERENCES users(id),
    envelope     BLOB NOT NULL,
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER,
    CHECK ((type = 'user') = (recipient_id IS NOT NULL))
) STRICT;
CREATE INDEX shares_owner ON shares(owner_id);
CREATE INDEX shares_recipient ON shares(recipient_id);
CREATE INDEX shares_node ON shares(node_id);

CREATE TABLE api_tokens (
    id           TEXT PRIMARY KEY,
    user_id      TEXT NOT NULL REFERENCES users(id),
    device_id    TEXT REFERENCES devices(id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    secret_hash  BLOB NOT NULL,
    scopes       TEXT NOT NULL DEFAULT '',
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER,
    last_used_at INTEGER
) STRICT;
CREATE INDEX api_tokens_user ON api_tokens(user_id);

CREATE TABLE api_requests (
    id       INTEGER PRIMARY KEY,
    at       INTEGER NOT NULL,
    token_id TEXT,
    user_id  TEXT,
    method   TEXT NOT NULL,
    route    TEXT NOT NULL,
    status   INTEGER NOT NULL,
    ip       TEXT NOT NULL
) STRICT;
CREATE INDEX api_requests_at ON api_requests(at);

CREATE TABLE events (
    id      INTEGER PRIMARY KEY,
    at      INTEGER NOT NULL,
    user_id TEXT,
    type    TEXT NOT NULL,
    ip      TEXT NOT NULL,
    detail  TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX events_at ON events(at);
CREATE INDEX events_user ON events(user_id, at);

-- users.used_bytes and users.node_count: 1024 bytes overhead per node and share, 4096 per content and upload.
CREATE TRIGGER nodes_added AFTER INSERT ON nodes BEGIN
    UPDATE users SET node_count = node_count + 1, used_bytes = used_bytes + 1024 + length(new.key_envelope) + length(new.meta_envelope)
        + coalesce(length(new.content_key_envelope), 0) + coalesce(length(new.manifest_envelope), 0) WHERE id = new.user_id;
END;
CREATE TRIGGER nodes_removed AFTER DELETE ON nodes BEGIN
    UPDATE users SET node_count = node_count - 1, used_bytes = used_bytes - 1024 - length(old.key_envelope) - length(old.meta_envelope)
        - coalesce(length(old.content_key_envelope), 0) - coalesce(length(old.manifest_envelope), 0) WHERE id = old.user_id;
END;
CREATE TRIGGER nodes_changed AFTER UPDATE OF key_envelope, meta_envelope, content_key_envelope, manifest_envelope ON nodes BEGIN
    UPDATE users SET used_bytes = used_bytes + length(new.key_envelope) - length(old.key_envelope)
        + length(new.meta_envelope) - length(old.meta_envelope)
        + coalesce(length(new.content_key_envelope), 0) - coalesce(length(old.content_key_envelope), 0)
        + coalesce(length(new.manifest_envelope), 0) - coalesce(length(old.manifest_envelope), 0) WHERE id = new.user_id;
END;
CREATE TRIGGER contents_added AFTER INSERT ON contents BEGIN
    UPDATE users SET used_bytes = used_bytes + 4096 + new.encrypted_size WHERE id = new.user_id;
END;
CREATE TRIGGER contents_removed AFTER DELETE ON contents BEGIN
    UPDATE users SET used_bytes = used_bytes - 4096 - old.encrypted_size WHERE id = old.user_id;
END;
CREATE TRIGGER uploads_added AFTER INSERT ON uploads BEGIN
    UPDATE users SET used_bytes = used_bytes + 4096 + new.encrypted_size WHERE id = new.user_id;
END;
CREATE TRIGGER uploads_removed AFTER DELETE ON uploads BEGIN
    UPDATE users SET used_bytes = used_bytes - 4096 - old.encrypted_size WHERE id = old.user_id;
END;
CREATE TRIGGER shares_added AFTER INSERT ON shares BEGIN
    UPDATE users SET used_bytes = used_bytes + 1024 + length(new.envelope) WHERE id = new.owner_id;
END;
CREATE TRIGGER shares_removed AFTER DELETE ON shares BEGIN
    UPDATE users SET used_bytes = used_bytes - 1024 - length(old.envelope) WHERE id = old.owner_id;
END;
