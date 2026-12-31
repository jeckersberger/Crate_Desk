package postgres

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jeckersberger/EquipFlow/services/auth/internal/application"
)

func TestBackupCopyRepository(t *testing.T) {
	smtp, _, _ := smtpDB(t)
	ctx := context.Background()
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "migrations", "011_backup_copy.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := smtp.pool.Exec(ctx, string(raw)); err != nil {
		t.Fatal(err)
	}
	repo := NewBackupCopyRepo(smtp.pool, smtp.codec)
	if settings, _, err := repo.Load(ctx); err != nil || settings.Kind != "" {
		t.Fatalf("empty: %+v, %v", settings, err)
	}
	want := application.BackupCopySettings{Kind: "webdav", URL: "https://nas/a", Username: "u", Password: "synthetisch", Fingerprint: "ab", Passphrase: "synthetisches Kennwort", KeepDays: 30}
	if err := repo.SaveSettings(ctx, want); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	if err := repo.SaveResult(ctx, application.BackupCopyResult{LastSuccessAt: &now, LastFile: "datei", LastError: "FULL"}); err != nil {
		t.Fatal(err)
	}
	got, result, err := repo.Load(ctx)
	if err != nil || got != want || result.LastFile != "datei" || !result.LastSuccessAt.Equal(now) || result.LastFailureAt != nil {
		t.Fatalf("got %+v %+v, %v", got, result, err)
	}
	var sealed []byte
	if err := smtp.pool.QueryRow(ctx, `SELECT secret FROM backup_copy`).Scan(&sealed); err != nil || bytes.Contains(sealed, []byte("synthetisch")) {
		t.Fatalf("secret is readable, %v", err)
	}
	want.KeepDays = 7
	if err := repo.SaveSettings(ctx, want); err != nil {
		t.Fatal(err)
	}
	if got, result, err = repo.Load(ctx); err != nil || got.KeepDays != 7 || result.LastFile != "" {
		t.Fatalf("changed: %+v %+v, %v", got, result, err)
	}
	if err := repo.SaveSettings(ctx, application.BackupCopySettings{}); err != nil {
		t.Fatal(err)
	}
	if got, _, _ = repo.Load(ctx); got.Kind != "" {
		t.Fatal("still switched on")
	}
}
