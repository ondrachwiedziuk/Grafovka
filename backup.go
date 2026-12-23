package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"time"
)

const (
	backupPeriod = time.Minute
	backupCount  = 500 // older ones are deleted
	backupName   = "backup-20060102-150405.000.json"
)

type backupStatus struct {
	At    *time.Time `json:"at"`    // of the last one since the server started
	Error bool       `json:"error"` // the last one failed
}

// runBackups writes the game to a file every minute, if anything has changed.
func (a *App) runBackups(ctx context.Context) {
	tick := time.NewTicker(backupPeriod)
	defer tick.Stop()
	var saved [3]int
	for {
		a.mu.Lock()
		changes := [3]int{int(a.version), int(a.logVersion), 0}
		for _, v := range a.roomVersion {
			changes[2] += int(v)
		}
		a.mu.Unlock()
		if changes != saved && a.saveBackup() {
			saved = changes
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// saveBackup writes a backup now. A failure is shown to the admin, but does not stop anything.
func (a *App) saveBackup() bool {
	snap, _ := a.snapshot()
	err := writeBackup(a.backupDir, snap)
	if err != nil {
		log.Printf("backup: %v", err)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.backup.Error = err != nil
	if err == nil {
		a.backup.At = &snap.Saved
	}
	return err == nil
}

func writeBackup(dir string, snap Snapshot) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(snap, "", " ")
	if err != nil {
		return err
	}
	name := filepath.Join(dir, snap.Saved.UTC().Format(backupName))
	if err := writeFile(name, data, 0o600); err != nil {
		return err
	}
	files, err := filepath.Glob(filepath.Join(dir, "backup-????????-??????.???.json"))
	if err != nil {
		return err
	}
	slices.Sort(files)
	for _, old := range files[:max(0, len(files)-backupCount)] {
		if err := os.Remove(old); err != nil {
			return err
		}
	}
	return nil
}

// restore replaces the current game with a backup. The server must not be running, which
// openStore checks. The current game is backed up first.
func restore(ctx context.Context, store *Store, file, gamePath, backupDir string) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if snap.Game == nil {
		return fmt.Errorf("%s is not a backup", file)
	}
	if err := snap.Game.normalize(); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	current := Snapshot{Saved: time.Now()}
	if current.Game, err = loadGame(gamePath); err != nil {
		return err
	}
	if current.Events, err = store.Events(ctx); err != nil {
		return err
	}
	if current.Messages, err = store.Messages(ctx); err != nil {
		return err
	}
	if err := writeBackup(backupDir, current); err != nil {
		return err
	}
	if err := store.Restore(ctx, snap, func() error { return snap.Game.save(gamePath) }); err != nil {
		return err
	}
	log.Printf("restored the game from %s: %d events, %d messages", snap.Saved.Local().Format(time.DateTime), len(snap.Events), len(snap.Messages))
	return nil
}
