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

-- users.used_bytes: 1024 bytes overhead per safe, and 4096 per block of 1 MiB with its nonce and tag.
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
