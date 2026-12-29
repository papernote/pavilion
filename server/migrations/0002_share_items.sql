-- Shares hold several files and folders under a key of their own. Older shares sealed a node key directly,
-- which the server cannot convert, so they end here. No file is touched.
DELETE FROM shares;
DROP TRIGGER shares_added;
DROP TRIGGER shares_removed;
DROP TABLE shares;

CREATE TABLE shares (
    id           TEXT PRIMARY KEY,
    owner_id     TEXT NOT NULL REFERENCES users(id),
    type         TEXT NOT NULL CHECK (type IN ('user', 'link')),
    recipient_id TEXT REFERENCES users(id),
    envelope     BLOB NOT NULL,
    created_at   INTEGER NOT NULL,
    expires_at   INTEGER,
    CHECK ((type = 'user') = (recipient_id IS NOT NULL))
) STRICT;
CREATE INDEX shares_owner ON shares(owner_id);
CREATE INDEX shares_recipient ON shares(recipient_id);

-- owner_id repeats the owner of the share, because a cascade removes the share before its items.
CREATE TABLE share_items (
    share_id     TEXT NOT NULL REFERENCES shares(id) ON DELETE CASCADE,
    node_id      TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
    owner_id     TEXT NOT NULL REFERENCES users(id),
    key_envelope BLOB NOT NULL,
    PRIMARY KEY (share_id, node_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX share_items_node ON share_items(node_id);
CREATE INDEX share_items_owner ON share_items(owner_id);

-- users.used_bytes: 1024 bytes overhead per share, 128 per item.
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
