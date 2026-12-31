-- Keeps the IDs of ended shares, so that nobody can put other files behind an old link.
CREATE TABLE deleted_shares (
    id TEXT PRIMARY KEY
) STRICT, WITHOUT ROWID;
CREATE TRIGGER shares_ended AFTER DELETE ON shares BEGIN
    INSERT INTO deleted_shares (id) VALUES (old.id);
END;
