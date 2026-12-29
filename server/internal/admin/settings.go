// Package admin holds server settings, security events and administration.
package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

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
}

func defaultSettings() Settings {
	return Settings{PublicLinksEnabled: true, BackupIntervalHours: 24, BackupKeep: 7}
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

// Get reads the database every time, so a change applies to the next request.
func (s *SettingsStore) Get(ctx context.Context) (Settings, error) {
	return readSettings(ctx, s.db.Read())
}

// GetTx reads the settings inside a write transaction.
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

// Update applies change to the current settings in one transaction.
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

// SettingsPatch holds the changes to the settings; nil means unchanged.
type SettingsPatch struct {
	ExternalAPIEnabled  *bool  `json:"external_api_enabled"`
	RegistrationOpen    *bool  `json:"registration_open"`
	PublicLinksEnabled  *bool  `json:"public_links_enabled"`
	MaxLinkTTLDays      *int64 `json:"max_link_ttl_days"`
	DefaultQuotaBytes   *int64 `json:"default_quota_bytes"`
	MaxFileBytes        *int64 `json:"max_file_bytes"`
	BackupIntervalHours *int64 `json:"backup_interval_hours"`
	BackupKeep          *int64 `json:"backup_keep"`
}

// Patch validates and stores the changes and records them as one event.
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
		if err != nil || len(changed) == 0 {
			return err
		}
		return RecordTx(ctx, tx, Event{UserID: actor.UserID, Type: "settings_changed", IP: ip, Detail: strings.Join(changed, " ")})
	})
	return out, err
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
