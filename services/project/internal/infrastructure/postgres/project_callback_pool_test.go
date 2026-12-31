package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/project/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"github.com/rs/zerolog"
)

func TestPostgresProjectCallbackWithExhaustedWriterPool(t *testing.T) {
	fixture, p := testProjectDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	writerConfig := fixture.pool.Config()
	writerConfig.MaxConns = 1
	writerConfig.MinConns = 0
	writer, err := pgxpool.NewWithConfig(ctx, writerConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	lookupConfig := writer.Config()
	lookupConfig.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	lookup, err := pgxpool.NewWithConfig(ctx, lookupConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer lookup.Close()
	repo := NewProjectRepo(writer, lookup)
	service := application.NewProjectService(repo, nil, nil, zerolog.Nop())
	handler := httphandler.NewProjectHandler(service, zerolog.Nop())
	router := chi.NewRouter()
	router.Use(testutil.TestJWTMiddleware())
	router.Get("/api/v1/projects/{id}", handler.Get)
	server := httptest.NewServer(router)
	defer server.Close()
	client := &http.Client{Timeout: time.Second}
	token := testutil.MakeTestToken(uuid.New(), p.TenantID, "callback@test.invalid", "admin")
	wrongTenant := testutil.MakeTestToken(uuid.New(), uuid.New(), "other@test.invalid", "admin")
	readCallback := func(auth string) (int, string, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/api/v1/projects/"+p.ID.String(), nil)
		if err != nil {
			return 0, "", err
		}
		if auth != "" {
			req.Header.Set("Authorization", "Bearer "+auth)
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, "", err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return resp.StatusCode, "", nil
		}
		var payload struct {
			Data domain.Project `json:"data"`
		}
		err = json.NewDecoder(resp.Body).Decode(&payload)
		return resp.StatusCode, payload.Data.Status, err
	}
	err = repo.WithProjectLock(ctx, p.ID, p.TenantID, func(txctx context.Context) error {
		if writer.Stat().AcquiredConns() != 1 {
			return errors.New("test did not exhaust writer pool")
		}
		if err := repo.UpdateStatus(txctx, p.ID, p.TenantID, domain.ProjectStatusCompleted); err != nil {
			return err
		}
		own, err := repo.GetByID(txctx, p.ID, p.TenantID)
		if err != nil {
			return err
		}
		if own.Status != domain.ProjectStatusCompleted {
			return errors.New("transaction read lost uncommitted write")
		}
		// The inventory request waits for this ordinary authenticated GET before the
		// outer project transaction may commit. It must see committed master state.
		code, status, err := readCallback(token)
		if err != nil || code != 200 || status != domain.ProjectStatusActive {
			return fmt.Errorf("callback starved or saw uncommitted state: code=%d status=%s err=%w", code, status, err)
		}
		for _, tc := range []struct {
			token string
			want  int
		}{{wrongTenant, 404}, {"", 401}} {
			code, _, err := readCallback(tc.token)
			if err != nil || code != tc.want {
				return fmt.Errorf("callback authentication/tenant guard: code=%d want=%d err=%w", code, tc.want, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	code, status, err := readCallback(token)
	if err != nil || code != 200 || status != domain.ProjectStatusCompleted {
		t.Fatalf("lookup missed committed state: %d %s %v", code, status, err)
	}
	_, err = lookup.Exec(ctx, `UPDATE projects SET name='unexpected write' WHERE id=$1`, p.ID)
	var pgerr *pgconn.PgError
	if !errors.As(err, &pgerr) || pgerr.Code != "25006" {
		t.Fatalf("lookup pool was not read-only: %v", err)
	}
}
