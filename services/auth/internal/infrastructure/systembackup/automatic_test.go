package systembackup

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

func TestAutomaticStateRoundTripStaysHidden(t *testing.T) {
	directory := t.TempDir()
	manager, err := New(Config{Directory: directory, Host: "postgres", Port: "5432", User: "cratedesk"})
	if err != nil {
		t.Fatal(err)
	}
	if state, err := manager.LoadAutomaticState(); err != nil || state.LastSuccessAt != nil {
		t.Fatalf("missing state must be empty: %+v %v", state, err)
	}
	at := time.Date(2026, 12, 24, 1, 30, 0, 0, time.UTC)
	if err := manager.SaveAutomaticState(application.AutomaticBackupState{LastSuccessAt: &at, LastSuccessFile: "x"}); err != nil {
		t.Fatal(err)
	}
	state, err := manager.LoadAutomaticState()
	if err != nil || state.LastSuccessAt == nil || !state.LastSuccessAt.Equal(at) {
		t.Fatalf("state lost: %+v %v", state, err)
	}
	if entries, err := manager.List(context.Background()); err != nil || len(entries) != 0 {
		t.Fatalf("state file must not be listed: %+v %v", entries, err)
	}
	if err := os.WriteFile(filepath.Join(directory, automaticStateFile), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.LoadAutomaticState(); err == nil {
		t.Fatal("broken state must be reported")
	}
}

func TestAutomaticRetentionKeepsManualAndImportedBackups(t *testing.T) {
	directory := t.TempDir()
	manager, err := New(Config{Directory: directory, Host: "postgres", Port: "5432", User: "cratedesk", RetentionDays: 7})
	if err != nil {
		t.Fatal(err)
	}
	old := time.Now().AddDate(0, 0, -30)
	names := map[string]string{
		"cratedesk_20261001_010000000.sql.gz":        "Manuell",
		"cratedesk_import_20261001_010000000.sql.gz": "Importiert",
		"cratedesk_auto_20261001_010000000.sql.gz":   "Automatisch",
	}
	for name, kind := range names {
		path := filepath.Join(directory, name)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, old, old); err != nil {
			t.Fatal(err)
		}
		if kindOf(name) != kind {
			t.Errorf("%s: unexpected kind %s", name, kindOf(name))
		}
	}
	manager.removeExpiredLocked(automaticPrefix)
	entries, err := manager.List(context.Background())
	if err != nil || len(entries) != 2 {
		t.Fatalf("only the old automatic backup may expire: %+v %v", entries, err)
	}
	for _, item := range entries {
		if item.Type == "Automatisch" {
			t.Error("old automatic backup was kept")
		}
	}
}
