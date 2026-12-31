// Package admin holds server settings, security events and administration.
package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"pavilion/server/internal/database"
	"pavilion/server/internal/identity"
)

type Settings struct {
	ExternalAPIEnabled  bool  `json:"external_api_enabled"`
	RegistrationOpen    bool  `json:"registration_open"`
	PublicLinksEnabled  bool  `json:"public_links_enabled"`
	MaxLinkTTLDays      int64 `json:"max_link_ttl_days"`
	DefaultQuotaBytes   int64 `json:"default_quota_bytes"`
	MaxFileBytes        int64 `json:"max_file_bytes"`
	BackupIntervalHours int64 `json:"backup_interval_hours"`
	BackupKeep          int64 `json:"backup_keep"`
	TrashNeverAllowed   bool  `json:"trash_never_allowed"`
	// TrashQuotaPercent is the share of trashed bytes that counts towards the quota.
	TrashQuotaPercent int64 `json:"trash_quota_percent"`
}

func defaultSettings() Settings {
	return Settings{PublicLinksEnabled: true, BackupIntervalHours: 24, BackupKeep: 7, TrashNeverAllowed: true, TrashQuotaPercent: 100}
}

const settingsKey = "settings"

type SettingsStore struct {
	db *database.DB
}

func NewSettingsStore(db *database.DB) *SettingsStore {
	return &SettingsStore{db: db}
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Get reads the database each time, so changes apply to the next request.
func (s *SettingsStore) Get(ctx context.Context) (Settings, error) {
	return readSettings(ctx, s.db.Read())
}

func (s *SettingsStore) GetTx(ctx context.Context, tx *sql.Tx) (Settings, error) {
	return readSettings(ctx, tx)
}

func readSettings(ctx context.Context, q querier) (Settings, error) {
	out := defaultSettings()
	var raw string
	err := q.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, settingsKey).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return Settings{}, fmt.Errorf("read settings: %w", err)
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return Settings{}, fmt.Errorf("decode settings: %w", err)
	}
	return out, nil
}

func (s *SettingsStore) Update(ctx context.Context, change func(*Settings) error) (Settings, error) {
	var out Settings
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		var err error
		out, err = updateSettings(ctx, tx, change)
		return err
	})
	return out, err
}

func updateSettings(ctx context.Context, tx *sql.Tx, change func(*Settings) error) (Settings, error) {
	out, err := readSettings(ctx, tx)
	if err != nil {
		return out, err
	}
	if err := change(&out); err != nil {
		return out, err
	}
	raw, err := json.Marshal(out)
	if err != nil {
		return out, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?)
		ON CONFLICT (key) DO UPDATE SET value = excluded.value`, settingsKey, string(raw))
	return out, err
}

// Nil fields mean unchanged.
type SettingsPatch struct {
	ExternalAPIEnabled  *bool  `json:"external_api_enabled"`
	RegistrationOpen    *bool  `json:"registration_open"`
	PublicLinksEnabled  *bool  `json:"public_links_enabled"`
	MaxLinkTTLDays      *int64 `json:"max_link_ttl_days"`
	DefaultQuotaBytes   *int64 `json:"default_quota_bytes"`
	MaxFileBytes        *int64 `json:"max_file_bytes"`
	BackupIntervalHours *int64 `json:"backup_interval_hours"`
	BackupKeep          *int64 `json:"backup_keep"`
	TrashNeverAllowed   *bool  `json:"trash_never_allowed"`
	TrashQuotaPercent   *int64 `json:"trash_quota_percent"`
}

func (s *SettingsStore) Patch(ctx context.Context, p SettingsPatch, actor identity.Principal, ip string) (Settings, error) {
	var out Settings
	err := s.db.Write(ctx, func(tx *sql.Tx) error {
		if err := recheckAdmin(ctx, tx, actor); err != nil {
			return err
		}
		var changed []string
		var err error
		out, err = updateSettings(ctx, tx, func(cur *Settings) error {
			changed, err = p.apply(cur)
			return err
		})
		if err == nil && !out.TrashNeverAllowed {
			err = endKeptTrash(ctx, tx)
		}
		if err != nil || len(changed) == 0 {
			return err
		}
		return RecordTx(ctx, tx, Event{UserID: actor.UserID, Type: "settings_changed", IP: ip, Detail: strings.Join(changed, " ")})
	})
	return out, err
}

// Users who kept their trash forever get the longest period, which starts now so nothing is lost at once.
func endKeptTrash(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `UPDATE nodes SET trashed_at = ? WHERE trashed_at IS NOT NULL
		AND user_id IN (SELECT id FROM users WHERE trash_days = 0)`, time.Now().UnixMilli()); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE users SET trash_days = 90 WHERE trash_days = 0`)
	return err
}

func (p SettingsPatch) apply(s *Settings) ([]string, error) {
	var changed []string
	for _, f := range []struct {
		name string
		from *bool
		to   *bool
	}{
		{"external_api_enabled", p.ExternalAPIEnabled, &s.ExternalAPIEnabled},
		{"registration_open", p.RegistrationOpen, &s.RegistrationOpen},
		{"public_links_enabled", p.PublicLinksEnabled, &s.PublicLinksEnabled},
		{"trash_never_allowed", p.TrashNeverAllowed, &s.TrashNeverAllowed},
	} {
		if f.from != nil && *f.from != *f.to {
			*f.to = *f.from
			changed = append(changed, fmt.Sprintf("%s=%t", f.name, *f.to))
		}
	}
	for _, f := range []struct {
		name string
		from *int64
		to   *int64
		max  int64
	}{
		{"max_link_ttl_days", p.MaxLinkTTLDays, &s.MaxLinkTTLDays, 3650},
		{"default_quota_bytes", p.DefaultQuotaBytes, &s.DefaultQuotaBytes, maxSafeInteger},
		{"max_file_bytes", p.MaxFileBytes, &s.MaxFileBytes, maxSafeInteger},
		{"backup_interval_hours", p.BackupIntervalHours, &s.BackupIntervalHours, 8760},
		{"backup_keep", p.BackupKeep, &s.BackupKeep, 1000},
		{"trash_quota_percent", p.TrashQuotaPercent, &s.TrashQuotaPercent, 100},
	} {
		if f.from == nil {
			continue
		}
		if *f.from < 0 || *f.from > f.max {
			return nil, InputError(fmt.Sprintf("%s must be between 0 and %d", f.name, f.max))
		}
		if *f.from != *f.to {
			*f.to = *f.from
			changed = append(changed, fmt.Sprintf("%s=%d", f.name, *f.to))
		}
	}
	return changed, nil
}
