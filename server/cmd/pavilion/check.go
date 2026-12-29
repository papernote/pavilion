package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"strings"

	"pavilion/server/internal/config"
	"pavilion/server/internal/database"
	"pavilion/server/internal/instance"
	"pavilion/server/internal/storage"
)

func (c command) check(ctx context.Context, args []string) error {
	fs, file := c.flags("check", "")
	remove := fs.Bool("delete-unreferenced", false, "delete objects that the database does not know; the server must be stopped")
	yes := fs.Bool("yes", false, "with -delete-unreferenced: do not ask for confirmation")
	doubtful := fs.Bool("accept-doubtful-database", false, "with -delete-unreferenced: delete even if the database is empty or listed contents are missing")
	cfg, err := c.load(fs, file, args, 0)
	if err != nil {
		return err
	}
	if *remove {
		release, err := instance.Lock(cfg)
		if err != nil {
			return err
		}
		defer release()
	}
	store := storage.View(cfg.StoragePath, cfg.UploadsPath)
	r, err := instance.Check(ctx, cfg.DatabasePath, store)
	if err != nil {
		return err
	}
	for _, l := range r.Missing {
		fmt.Fprintf(c.stdout, "missing %s (user %s)\n", l.ContentID, l.Username)
	}
	for _, l := range r.Damaged {
		fmt.Fprintf(c.stdout, "damaged %s (user %s)\n", l.ContentID, l.Username)
	}
	for _, id := range r.Unreferenced {
		fmt.Fprintf(c.stdout, "unreferenced %s\n", id)
	}
	for _, m := range r.Miscounted {
		fmt.Fprintf(c.stdout, "miscounted user %s: used_bytes %d instead of %d, node_count %d instead of %d\n",
			m.Username, m.UsedBytes, m.ActualBytes, m.Nodes, m.ActualNodes)
	}
	fmt.Fprintf(c.stdout, "database: instance %s, %d contents, %d missing, %d damaged, %d users miscounted\n",
		orNone(r.DatabaseID), r.Contents, len(r.Missing), len(r.Damaged), len(r.Miscounted))
	fmt.Fprintf(c.stdout, "storage: instance %s, %d objects, %d unreferenced\n", orNone(r.StorageID), r.Objects, len(r.Unreferenced))
	if *remove {
		// With the wrong database every object would look unreferenced.
		if r.DatabaseID == "" || r.DatabaseID != r.StorageID {
			return errors.New("nothing was deleted: the database and storage_path are not paired")
		}
		if doubt := r.Doubt(); doubt != "" {
			fmt.Fprintf(c.stdout, "WARNING: %s, so it may be the wrong or an outdated database.\n", doubt)
			if !*doubtful {
				return errors.New("nothing was deleted: " + doubt + "; add -accept-doubtful-database only if you are sure that this is the database you keep")
			}
		}
		if err := c.deleteUnreferenced(ctx, cfg, store, r, *yes); err != nil {
			return err
		}
	}
	if len(r.Missing)+len(r.Damaged)+len(r.Miscounted) > 0 || r.DatabaseID != r.StorageID {
		return errors.New("the database and the stored files do not match")
	}
	return nil
}

func (c command) deleteUnreferenced(ctx context.Context, cfg *config.Config, store *storage.Store, r instance.Report, yes bool) error {
	old, err := instance.OldUnreferenced(ctx, r, store)
	if err != nil {
		return err
	}
	fmt.Fprintf(c.stdout, "to delete: %d unreferenced objects, %d bytes; %d younger than 24 hours are kept\n", len(old.IDs), old.Bytes, old.Young)
	if len(old.IDs) == 0 {
		return nil
	}
	fmt.Fprintln(c.stdout, "WARNING: if this database was restored from a backup, these include the files uploaded after that backup.")
	fmt.Fprintln(c.stdout, "They cannot be recovered afterwards, not even with a newer database.")
	if !yes {
		want := fmt.Sprintf("delete %d", len(old.IDs))
		fmt.Fprintf(c.stdout, "Type %q to continue: ", want)
		answer, _ := bufio.NewReader(c.stdin).ReadString('\n')
		if strings.TrimSpace(answer) != want {
			return errors.New("nothing was deleted")
		}
	}
	n, err := instance.DeleteUnreferenced(ctx, cfg.DatabasePath, store, old.IDs)
	fmt.Fprintf(c.stdout, "deleted %d objects\n", n)
	return err
}

func orNone(id string) string {
	if id == "" {
		return "none"
	}
	return id
}

func (c command) pair(ctx context.Context, args []string) error {
	fs, file := c.flags("pair", "")
	cfg, err := c.load(fs, file, args, 0)
	if err != nil {
		return err
	}
	release, err := instance.Lock(cfg)
	if err != nil {
		return err
	}
	defer release()
	store, err := storage.New(cfg.StoragePath, cfg.UploadsPath)
	if err != nil {
		return err
	}
	db, err := database.Open(ctx, cfg.DatabasePath, cfg.BackupPath)
	if err != nil {
		return err
	}
	defer db.Close()
	id, err := instance.Pair(ctx, db, store)
	if err != nil {
		return err
	}
	fmt.Fprintln(c.stdout, "paired as instance", id)
	return nil
}
