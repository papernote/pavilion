-- Finding the live folders of a user would otherwise read every file.
CREATE INDEX nodes_folders ON nodes(user_id, parent_id) WHERE kind = 'folder' AND trashed_at IS NULL;
CREATE INDEX nodes_starred ON nodes(user_id) WHERE starred = 1;
