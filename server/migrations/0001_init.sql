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
    last_login_at            INTEGER,
    -- NULL while two-factor sign-in is off.
    totp_secret              BLOB,
    -- The last accepted time step, so that no code works twice.
    totp_last_step           INTEGER NOT NULL DEFAULT 0,
    -- Trash is deleted automatically after this many days; 0 keeps it forever.
    trash_days               INTEGER NOT NULL DEFAULT 30 CHECK (trash_days IN (0, 1, 7, 30, 90))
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
    public_key   BLOB NOT NULL,
    secret_hash  BLOB,
    envelope     BLOB NOT NULL,
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    last_ip      TEXT NOT NULL DEFAULT ''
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
CREATE INDEX nodes_trashed ON nodes(user_id, trashed_at) WHERE trashed_at IS NOT NULL;
-- Finding the live folders of a user would otherwise read every file.
CREATE INDEX nodes_folders ON nodes(user_id, parent_id) WHERE kind = 'folder' AND trashed_at IS NULL;
CREATE INDEX nodes_starred ON nodes(user_id) WHERE starred = 1;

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
    id             TEXT PRIMARY KEY,
    owner_id       TEXT NOT NULL REFERENCES users(id),
    type           TEXT NOT NULL CHECK (type IN ('user', 'link')),
    recipient_id   TEXT REFERENCES users(id),
    envelope       BLOB NOT NULL,
    created_at     INTEGER NOT NULL,
    expires_at     INTEGER,
    -- The hash is of a proof that a client derives from the secret of the link and its password.
    password_kdf   TEXT,
    password_hash  BLOB CHECK ((password_hash IS NULL) = (password_kdf IS NULL) AND (password_hash IS NULL OR type = 'link')),
    -- The key of the share, sealed under the vault key of its owner; only shares that take new items have it.
    owner_envelope BLOB,
    CHECK ((type = 'user') = (recipient_id IS NOT NULL))
) STRICT;
CREATE INDEX shares_owner ON shares(owner_id);
CREATE INDEX shares_recipient ON shares(recipient_id);
CREATE INDEX shares_updating ON shares(owner_id) WHERE owner_envelope IS NOT NULL;

-- owner_id repeats the owner of the share, because a cascade removes the share before its items.
CREATE TABLE share_items (
    share_id     TEXT NOT NULL REFERENCES shares(id) ON DELETE CASCADE,
    node_id      TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    owner_id     TEXT NOT NULL REFERENCES users(id),
    key_envelope BLOB NOT NULL,
    -- What the owner chose to share; everything else in an updating share is there because it is below.
    picked       INTEGER NOT NULL DEFAULT 0 CHECK (picked IN (0, 1)),
    PRIMARY KEY (share_id, node_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX share_items_node ON share_items(node_id);
CREATE INDEX share_items_owner ON share_items(owner_id);

-- Keeps the IDs of ended shares, so that nobody can put other files behind an old link.
CREATE TABLE deleted_shares (
    id TEXT PRIMARY KEY
) STRICT, WITHOUT ROWID;

-- A safe is what the interface calls a vault. Its files exist only inside the encrypted index, never as nodes.
CREATE TABLE safes (
    id             TEXT PRIMARY KEY,
    user_id        TEXT NOT NULL REFERENCES users(id),
    header         BLOB NOT NULL,
    index_envelope BLOB NOT NULL,
    revision       INTEGER NOT NULL DEFAULT 1,
    -- A deleted safe stays until all of its blocks are gone.
    deleted        INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX safes_user ON safes(user_id);
CREATE INDEX safes_deleted ON safes(id) WHERE deleted = 1;

CREATE TABLE safe_blocks (
    id         TEXT PRIMARY KEY,
    safe_id    TEXT NOT NULL REFERENCES safes(id),
    user_id    TEXT NOT NULL REFERENCES users(id),
    stored     INTEGER NOT NULL DEFAULT 0,
    expires_at INTEGER -- NULL once the index refers to the block
) STRICT, WITHOUT ROWID;
CREATE INDEX safe_blocks_safe ON safe_blocks(safe_id, expires_at);
CREATE INDEX safe_blocks_user ON safe_blocks(user_id);
CREATE INDEX safe_blocks_expiry ON safe_blocks(expires_at) WHERE expires_at IS NOT NULL;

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

-- users.used_bytes and users.node_count: 1024 bytes overhead per node, share and safe, 128 per share item, 4096 per content, upload and safe block.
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
CREATE TRIGGER share_items_added AFTER INSERT ON share_items BEGIN
    UPDATE users SET used_bytes = used_bytes + 128 + length(new.key_envelope) WHERE id = new.owner_id;
END;
-- A share ends with its last item.
CREATE TRIGGER share_items_removed AFTER DELETE ON share_items BEGIN
    UPDATE users SET used_bytes = used_bytes - 128 - length(old.key_envelope) WHERE id = old.owner_id;
    DELETE FROM shares WHERE id = old.share_id AND NOT EXISTS (SELECT 1 FROM share_items WHERE share_id = old.share_id);
END;
CREATE TRIGGER safes_added AFTER INSERT ON safes BEGIN
    UPDATE users SET used_bytes = used_bytes + 1024 + length(new.header) + length(new.index_envelope) WHERE id = new.user_id;
END;
CREATE TRIGGER safes_removed AFTER DELETE ON safes BEGIN
    UPDATE users SET used_bytes = used_bytes - 1024 - length(old.header) - length(old.index_envelope) WHERE id = old.user_id;
END;
CREATE TRIGGER safes_changed AFTER UPDATE OF header, index_envelope ON safes BEGIN
    UPDATE users SET used_bytes = used_bytes + length(new.header) - length(old.header)
        + length(new.index_envelope) - length(old.index_envelope) WHERE id = new.user_id;
END;
CREATE TRIGGER safe_blocks_added AFTER INSERT ON safe_blocks BEGIN
    UPDATE users SET used_bytes = used_bytes + 4096 + 1048604 WHERE id = new.user_id;
END;
CREATE TRIGGER safe_blocks_removed AFTER DELETE ON safe_blocks BEGIN
    UPDATE users SET used_bytes = used_bytes - 4096 - 1048604 WHERE id = old.user_id;
END;
CREATE TRIGGER shares_ended AFTER DELETE ON shares BEGIN
    INSERT INTO deleted_shares (id) VALUES (old.id);
END;
