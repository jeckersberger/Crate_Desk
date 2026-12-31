package systembackup

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestImportListOpenAndDelete(t *testing.T) {
	directory := t.TempDir()
	manager, err := New(Config{Directory: directory, Host: "postgres", Port: "5432", User: "cratedesk", RetentionDays: 7})
	if err != nil {
		t.Fatal(err)
	}
	manager.now = func() time.Time { return time.Date(2026, 10, 4, 16, 30, 15, 123_000_000, time.UTC) }

	entry, err := manager.Import(context.Background(), validArchive(t))
	if err != nil {
		t.Fatal(err)
	}
	if entry.Filename != "cratedesk_import_20261004_163015123.sql.gz" || entry.Type != "Importiert" || entry.Size < minBackupSize {
		t.Fatalf("unexpected entry: %#v", entry)
	}

	entries, err := manager.List(context.Background())
	if err != nil || len(entries) != 1 || entries[0].Filename != entry.Filename {
		t.Fatalf("unexpected list: %#v, %v", entries, err)
	}
	opened, err := manager.Open(context.Background(), entry.Filename)
	if err != nil {
		t.Fatal(err)
	}
	content, err := io.ReadAll(opened.Reader)
	_ = opened.Reader.Close()
	if err != nil || int64(len(content)) != entry.Size {
		t.Fatalf("unexpected download: %d bytes, %v", len(content), err)
	}
	if err := manager.Delete(context.Background(), entry.Filename); err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Open(context.Background(), entry.Filename); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected missing backup, got %v", err)
	}
}

func TestImportRejectsInvalidArchiveAndFilename(t *testing.T) {
	manager, err := New(Config{Directory: t.TempDir(), Host: "postgres", Port: "5432", User: "cratedesk"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := manager.Import(context.Background(), strings.NewReader(strings.Repeat("invalid", 200))); !errors.Is(err, ErrInvalidBackup) {
		t.Fatalf("expected invalid backup, got %v", err)
	}
	if _, err := manager.Open(context.Background(), "../secret.sql.gz"); !errors.Is(err, ErrInvalidFilename) {
		t.Fatalf("expected invalid filename, got %v", err)
	}
}

func validArchive(t *testing.T) io.Reader {
	t.Helper()
	var compressed bytes.Buffer
	writer := gzip.NewWriter(&compressed)
	var sql strings.Builder
	sql.WriteString("--\n-- PostgreSQL database cluster dump\n--\n")
	for index := 0; index < 5000; index++ {
		_, _ = fmt.Fprintf(&sql, "INSERT INTO test VALUES (%d, 'backup-row-%08d');\n", index, index)
	}
	_, err := writer.Write([]byte(sql.String()))
	if err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return bytes.NewReader(compressed.Bytes())
}
