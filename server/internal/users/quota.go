package users

import "context"

// TrashDiscount is how much of used_bytes the quota ignores, because the administrator counts the trash only partly.
func TrashDiscount(ctx context.Context, q Querier, userID string) (int64, error) {
	var percent, trashed int64
	err := q.QueryRowContext(ctx, `SELECT coalesce((SELECT json_extract(value, '$.trash_quota_percent')
		FROM settings WHERE key = 'settings'), 100)`).Scan(&percent)
	if err != nil || percent >= 100 {
		return 0, err
	}
	// The overheads match the triggers; content that a live copy shares counts in full.
	err = q.QueryRowContext(ctx, `WITH RECURSIVE trash(id, content_id, bytes) AS (
		SELECT id, content_id, 1024 + length(key_envelope) + length(meta_envelope) + coalesce(length(content_key_envelope), 0)
			+ coalesce(length(manifest_envelope), 0) FROM nodes WHERE user_id = ?1 AND trashed_at IS NOT NULL
		UNION
		SELECT n.id, n.content_id, 1024 + length(n.key_envelope) + length(n.meta_envelope) + coalesce(length(n.content_key_envelope), 0)
			+ coalesce(length(n.manifest_envelope), 0) FROM trash CROSS JOIN nodes n ON n.user_id = ?1 AND n.parent_id = trash.id
	) SELECT (SELECT coalesce(sum(bytes), 0) FROM trash)
		+ (SELECT coalesce(sum(4096 + c.encrypted_size), 0) FROM contents c WHERE c.id IN (SELECT content_id FROM trash)
			AND NOT EXISTS (SELECT 1 FROM nodes n WHERE n.content_id = c.id AND n.id NOT IN (SELECT id FROM trash)))`, userID).Scan(&trashed)
	return trashed * (100 - percent) / 100, err
}
