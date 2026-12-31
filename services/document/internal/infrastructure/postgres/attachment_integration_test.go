package postgres

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/document/internal/domain"
)

func documentPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "document_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		defer admin.Close()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE"); err != nil {
			t.Error(err)
		}
	})
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestAttachmentContentRoundTripAndTenantIsolation(t *testing.T) {
	ctx := context.Background()
	pool := documentPool(t)
	if err := database.RunMigrations(ctx, pool, "../../../migrations"); err != nil {
		t.Fatal(err)
	}
	repo := NewAttachmentRepo(pool)
	tenant, foreign, reference := uuid.New(), uuid.New(), uuid.New()
	content := []byte("%PDF-1.7\n\x00\xffBinär")
	att := &domain.Attachment{ID: uuid.New(), TenantID: tenant, ReferenceID: reference, ReferenceType: "document",
		FileName: "Plan.pdf", FileSize: len(content), MimeType: "application/pdf", SHA256: strings.Repeat("a", 64)}
	if err := repo.Create(ctx, att, content); err != nil {
		t.Fatal(err)
	}
	got, stored, err := repo.Content(ctx, att.ID, tenant)
	if err != nil || !bytes.Equal(stored, content) || got.FileName != "Plan.pdf" || !got.HasContent {
		t.Fatalf("round trip failed: %+v %v", got, err)
	}
	if _, _, err := repo.Content(ctx, att.ID, foreign); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign tenant read content: %v", err)
	}
	if list, err := repo.ListByReference(ctx, foreign, reference, "document"); err != nil || len(list) != 0 {
		t.Fatalf("foreign tenant listed attachments: %v %v", list, err)
	}
	if err := repo.Delete(ctx, att.ID, foreign); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign tenant deleted attachment: %v", err)
	}
	// An attachment and its content belong to the same tenant.
	if _, err := pool.Exec(ctx, `UPDATE attachment_contents SET tenant_id = $1`, foreign); err == nil {
		t.Fatal("content could be moved to another tenant")
	}
	if err := repo.Delete(ctx, att.ID, tenant); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM attachment_contents`).Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("content survived deletion: %d %v", remaining, err)
	}
}

func TestAttachmentMigrationKeepsLegacyRows(t *testing.T) {
	ctx := context.Background()
	pool := documentPool(t)
	for _, name := range []string{"001_initial.sql", "002_document_numbers.sql"} {
		sql, err := os.ReadFile("../../../migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
	}
	tenant, reference, id := uuid.New(), uuid.New(), uuid.New()
	if _, err := pool.Exec(ctx, `INSERT INTO attachments(id,tenant_id,reference_id,reference_type,file_name,file_path)
		VALUES($1,$2,$3,'invoice','alt.pdf','/uploads/alt.pdf')`, id, tenant, reference); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"003_attachment_contents.sql", "004_photos_and_labels.sql"} {
		sql, err := os.ReadFile("../../../migrations/" + name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(sql)); err != nil {
			t.Fatal(err)
		}
	}
	repo := NewAttachmentRepo(pool)
	list, err := repo.ListByReference(ctx, tenant, reference, "invoice")
	if err != nil || len(list) != 1 || list[0].HasContent || list[0].Label != "" {
		t.Fatalf("legacy row lost or misreported: %+v %v", list, err)
	}
	if _, _, err := repo.Content(ctx, id, tenant); !errors.Is(err, domain.ErrAttachmentNoContent) {
		t.Fatalf("expected missing content, got %v", err)
	}
}
