package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/testutil"
	"github.com/jeckersberger/EquipFlow/services/project/internal/adapters/httphandler"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
	"github.com/rs/zerolog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func packingPGFixture(t *testing.T) (*ProjectRepo, *PacklistRepo, *domain.Project, *domain.Packlist) {
	t.Helper()
	fixture, p := testProjectDB(t)
	cfg := fixture.pool.Config()
	cfg.MaxConns = 1
	cfg.MinConns = 0
	writer, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(writer.Close)
	journal, err := pgxpool.NewWithConfig(context.Background(), writer.Config())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(journal.Close)
	lookupCfg := writer.Config()
	lookupCfg.ConnConfig.RuntimeParams["default_transaction_read_only"] = "on"
	lookup, err := pgxpool.NewWithConfig(context.Background(), lookupCfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(lookup.Close)
	project := NewProjectRepo(writer, lookup)
	repo := NewPacklistRepo(writer, lookup, journal)
	header := &domain.Packlist{ID: uuid.New(), ProjectID: p.ID, TenantID: p.TenantID, Name: "Packing", Status: "draft", Revision: 1, CreatedAt: time.Now()}
	if err := project.WithProjectLock(context.Background(), p.ID, p.TenantID, func(ctx context.Context) error { return repo.SavePackingHeader(ctx, header, true) }); err != nil {
		t.Fatal(err)
	}
	return project, repo, p, header
}
func TestPostgresPackingJournalSurvivesRollbackAndPreservesLegacy(t *testing.T) {
	project, repo, p, header := packingPGFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	legacy := &domain.PacklistItem{ID: uuid.New(), PacklistID: header.ID, EquipmentID: uuid.New(), QuantityPlanned: 8, QuantityPacked: 7, QuantityReturned: 6, Status: "returned", Damaged: true, Notes: "original history"}
	if err := repo.AddItem(ctx, legacy); err != nil {
		t.Fatal(err)
	}
	allocation := uuid.New()
	command := rental.PackingCommand{OperationID: uuid.New(), Action: "bind", ProjectID: p.ID, PacklistID: header.ID, ItemID: legacy.ID, AllocationID: allocation}
	op := &domain.PackingOperation{OperationID: command.OperationID, ProjectID: p.ID, PacklistID: header.ID, ItemID: legacy.ID, RequestHash: "reconcile:path:body", Action: "reconcile", Packing: &command, Original: legacy}
	projection := *legacy
	projection.AllocationID = &allocation
	projection.QuantityPlanned = 3
	projection.QuantityPacked = 0
	projection.QuantityReturned = 0
	projection.Status = "planned"
	projection.Damaged = false
	projection.PackingRevision = 1
	failure := errors.New("commit failure after accepted core")
	err := project.WithProjectLock(ctx, p.ID, p.TenantID, func(tx context.Context) error {
		if _, err := repo.PreparePackingOperation(tx, p.TenantID, op); err != nil {
			return err
		}
		if err := repo.SavePackingItem(tx, p.TenantID, p.ID, &projection); err != nil {
			return err
		}
		return failure
	})
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	stored, err := repo.FindPackingOperation(ctx, p.TenantID, op.OperationID)
	if err != nil || stored == nil || stored.Original.QuantityReturned != 6 || !stored.Original.Damaged || stored.Original.Notes != "original history" {
		t.Fatalf("journal lost %+v %v", stored, err)
	}
	metadata, err := repo.GetByID(ctx, header.ID, p.TenantID)
	if err != nil || !metadata.ReconciliationRequired {
		t.Fatalf("header legacy flag missing: %+v %v", metadata, err)
	}
	original, err := repo.GetItemByID(ctx, legacy.ID, p.TenantID)
	if err != nil || original.AllocationID != nil || original.QuantityReturned != 6 {
		t.Fatalf("projection rollback failed %+v %v", original, err)
	}
	if other, err := repo.FindPackingOperation(ctx, uuid.New(), op.OperationID); err != nil || other != nil {
		t.Fatal("journal tenant leak")
	}
	changed := *op
	changed.RequestHash = "different:path"
	if _, err := repo.PreparePackingOperation(ctx, p.TenantID, &changed); !apperrors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("key conflict %v", err)
	}
	err = project.WithProjectLock(ctx, p.ID, p.TenantID, func(tx context.Context) error {
		if err := project.RequireLegacyMaterialReconciled(tx, p.ID, p.TenantID); !apperrors.Is(err, apperrors.ErrConflict) {
			return fmt.Errorf("legacy close guard: %v", err)
		}
		retry := *op
		changedCommand := command
		changedCommand.ExpectedRevision = 77
		retry.Packing = &changedCommand
		frozen, err := repo.PreparePackingOperation(tx, p.TenantID, &retry)
		if err != nil {
			return err
		}
		if frozen.Packing.ExpectedRevision != 0 {
			return errors.New("revision refrozen")
		}
		if err := repo.SavePackingItem(tx, p.TenantID, p.ID, &projection); err != nil {
			return err
		}
		metadata, err := repo.GetByID(tx, header.ID, p.TenantID)
		if err != nil || metadata.ReconciliationRequired {
			return errors.New("transaction metadata ignored mapped item")
		}
		if err := project.RequireLegacyMaterialReconciled(tx, p.ID, p.TenantID); err != nil {
			return err
		}
		if err := project.RequireReservationHistoryPreserved(tx, p.ID, p.TenantID); !apperrors.Is(err, apperrors.ErrConflict) {
			return fmt.Errorf("mapped history deletion: %v", err)
		}
		return repo.FinishPackingOperation(tx, p.TenantID, op.OperationID, json.RawMessage(`{"accepted":true}`))
	})
	if err != nil {
		t.Fatal(err)
	}
	err = project.WithProjectLock(ctx, p.ID, p.TenantID, func(tx context.Context) error {
		stale := projection
		stale.PackingRevision = 0
		return repo.SavePackingItem(tx, p.TenantID, p.ID, &stale)
	})
	if !apperrors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("stale projection %v", err)
	}
	if err := project.WithProjectLock(ctx, p.ID, uuid.New(), func(tx context.Context) error { return repo.SavePackingItem(tx, p.TenantID, p.ID, &projection) }); !apperrors.Is(err, apperrors.ErrNotFound) {
		t.Fatal("foreign tenant bypass")
	}
}
func TestPostgresPackingCallbackWithExhaustedWriterPool(t *testing.T) {
	project, repo, p, header := packingPGFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	handler := httphandler.NewPacklistHandler(application.NewPacklistService(repo, project, zerolog.Nop()), zerolog.Nop())
	router := chi.NewRouter()
	router.Use(testutil.TestJWTMiddleware())
	router.Get("/packlists/{id}", handler.Get)
	server := httptest.NewServer(router)
	defer server.Close()
	client := &http.Client{Timeout: time.Second}
	read := func(tenant uuid.UUID, want int) error {
		req, _ := http.NewRequestWithContext(ctx, "GET", server.URL+"/packlists/"+header.ID.String(), nil)
		if tenant != uuid.Nil {
			req.Header.Set("Authorization", "Bearer "+testutil.MakeTestToken(uuid.New(), tenant, "packing@test.invalid", "admin"))
		}
		resp, err := client.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != want {
			return fmt.Errorf("callback status %d != %d", resp.StatusCode, want)
		}
		if want == 200 {
			var body struct {
				Data domain.Packlist `json:"data"`
			}
			if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
				return err
			}
			if body.Data.Status != "draft" {
				return errors.New("callback saw uncommitted header")
			}
		}
		return nil
	}
	err := project.WithProjectLock(ctx, p.ID, p.TenantID, func(tx context.Context) error {
		if project.pool.Stat().AcquiredConns() != 1 {
			return errors.New("writer not exhausted")
		}
		next := *header
		next.Status = "complete"
		next.Revision = 2
		if err := repo.SavePackingHeader(tx, &next, false); err != nil {
			return err
		}
		own, err := repo.GetByID(tx, header.ID, p.TenantID)
		if err != nil {
			return err
		}
		if own.Status != "complete" {
			return errors.New("transaction did not read own write")
		}
		for _, tc := range []struct {
			tenant uuid.UUID
			code   int
		}{{p.TenantID, 200}, {uuid.New(), 404}, {uuid.Nil, 401}} {
			if err := read(tc.tenant, tc.code); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
func TestPostgresPackingPreparedOperationAloneProtectsProjectHistory(t *testing.T) {
	project, repo, p, header := packingPGFixture(t)
	ctx := context.Background()
	op := &domain.PackingOperation{OperationID: uuid.New(), ProjectID: p.ID, PacklistID: header.ID, Action: "bind", RequestHash: "pending"}
	if _, err := repo.PreparePackingOperation(ctx, p.TenantID, op); err != nil {
		t.Fatal(err)
	}
	err := project.WithProjectLock(ctx, p.ID, p.TenantID, func(tx context.Context) error {
		return project.RequireReservationHistoryPreserved(tx, p.ID, p.TenantID)
	})
	if !apperrors.Is(err, apperrors.ErrConflict) {
		t.Fatalf("pending remote acceptance history removable: %v", err)
	}
}
