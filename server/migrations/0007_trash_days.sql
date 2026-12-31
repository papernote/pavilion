-- Trash is deleted automatically after this many days.
ALTER TABLE users ADD COLUMN trash_days INTEGER NOT NULL DEFAULT 30 CHECK (trash_days IN (1, 7, 30, 90));
CREATE INDEX nodes_trashed ON nodes(user_id, trashed_at) WHERE trashed_at IS NOT NULL;
-- The trash was kept forever until now, so nobody may lose old items right after the update.
UPDATE nodes SET trashed_at = CAST(unixepoch('subsec') * 1000 AS INTEGER) WHERE trashed_at IS NOT NULL;
