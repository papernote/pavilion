package admin

import (
	"context"
	"database/sql"
	"sync"
	"time"

	"pavilion/server/internal/database"
	"pavilion/server/internal/identity"
)

const backupRetry = 15 * time.Minute

// Backups makes database backups; only one runs at a time.
type Backups struct {
	db       *database.DB
	dir      string
	settings *SettingsStore

	mu       sync.Mutex
	failedAt time.Time
}

func NewBackups(db *database.DB, dir string, settings *SettingsStore) *Backups {
	return &Backups{db: db, dir: dir, settings: settings}
}

// List returns all backups, newest first.
func (b *Backups) List() ([]database.Backup, error) { return database.ListBackups(b.dir) }

// Create makes a manual backup, which is never pruned.
func (b *Backups) Create(ctx context.Context, actor identity.Principal, ip string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.db.Write(ctx, func(tx *sql.Tx) error { return recheckAdmin(ctx, tx, actor) }); err != nil {
		return err
	}
	made, err := b.db.Backup(ctx, b.dir, database.KindManual)
	if err != nil {
		return err
	}
	return Record(ctx, b.db, Event{UserID: actor.UserID, Type: "backup_created", IP: ip, Detail: made.Name})
}

// RunDue makes a scheduled backup when the newest one is older than the current interval.
func (b *Backups) RunDue(ctx context.Context) error {
	s, err := b.settings.Get(ctx)
	if err != nil || s.BackupIntervalHours == 0 {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	if !b.failedAt.IsZero() && now.Sub(b.failedAt) < backupRetry {
		return nil
	}
	last, found, err := b.db.LastBackup(ctx, b.dir, database.KindScheduled)
	if err != nil {
		return err
	}
	if found && now.Sub(last.CreatedAt) < time.Duration(s.BackupIntervalHours)*time.Hour {
		return nil
	}
	if _, err := b.db.Backup(ctx, b.dir, database.KindScheduled); err != nil {
		b.failedAt = now
		return err
	}
	b.failedAt = time.Time{}
	return b.db.PruneBackups(ctx, b.dir, database.KindScheduled, int(s.BackupKeep))
}
