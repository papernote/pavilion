-- The hash is of a proof that a client derives from the secret of the link and its password.
ALTER TABLE shares ADD COLUMN password_kdf TEXT;
ALTER TABLE shares ADD COLUMN password_hash BLOB
    CHECK ((password_hash IS NULL) = (password_kdf IS NULL) AND (password_hash IS NULL OR type = 'link'));
