-- The key of the share, sealed under the vault key of its owner; only shares that take new items have it.
ALTER TABLE shares ADD COLUMN owner_envelope BLOB;
CREATE INDEX shares_updating ON shares(owner_id) WHERE owner_envelope IS NOT NULL;

-- What the owner chose to share; everything else in an updating share is there because it is below.
ALTER TABLE share_items ADD COLUMN picked INTEGER NOT NULL DEFAULT 0 CHECK (picked IN (0, 1));
