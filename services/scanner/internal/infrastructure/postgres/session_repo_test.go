package postgres

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

func TestSessionCompletionSurvivesLostResponseAndConcurrentRetries(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required for scanner session persistence test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "scanner_session_" + uuid.New().String()[:8]
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+pgx.Identifier{schema}.Sanitize()); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		admin.Exec(context.Background(), "DROP SCHEMA "+pgx.Identifier{schema}.Sanitize()+" CASCADE")
		admin.Close()
	})
	if err = database.RunMigrations(ctx, pool, filepath.Join("..", "..", "..", "migrations")); err != nil {
		t.Fatal(err)
	}
	repo := NewSessionRepo(pool)
	session := &domain.ScanSession{ID: uuid.New(), TenantID: uuid.New(), StartedBy: uuid.New(), StartedAt: time.Now(), SessionType: domain.SessionTypeCheckout, Status: domain.SessionStatusActive, ItemsCount: 3}
	if err = repo.Create(ctx, session); err != nil {
		t.Fatal(err)
	}
	if err = repo.End(ctx, session.ID, uuid.New()); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign tenant completion: %v", err)
	}
	if err = repo.End(ctx, session.ID, session.TenantID); err != nil {
		t.Fatal(err)
	}
	accepted, err := repo.GetByID(ctx, session.ID, session.TenantID)
	if err != nil || accepted.EndedAt == nil || accepted.Status != domain.SessionStatusCompleted {
		t.Fatalf("missing completion: %+v %v", accepted, err)
	}
	var workers sync.WaitGroup
	results := make(chan error, 8)
	for i := 0; i < 8; i++ {
		workers.Add(1)
		go func() { defer workers.Done(); results <- repo.End(ctx, session.ID, session.TenantID) }()
	}
	workers.Wait()
	close(results)
	for retryErr := range results {
		if retryErr != nil {
			t.Fatalf("completion retry: %v", retryErr)
		}
	}
	recovered, err := repo.GetByID(ctx, session.ID, session.TenantID)
	if err != nil || !reflect.DeepEqual(accepted, recovered) {
		t.Fatalf("retry rewrote accepted completion: %+v %v", recovered, err)
	}
	if err = repo.End(ctx, uuid.New(), session.TenantID); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("unknown session accepted: %v", err)
	}
}
