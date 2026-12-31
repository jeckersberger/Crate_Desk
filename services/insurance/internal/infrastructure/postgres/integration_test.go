package postgres

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/insurance/internal/domain"
)

var migrationsDir = filepath.Join("..", "..", "..", "migrations")

// newSchema provides an empty schema of its own, so tests never touch other data.
func newSchema(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL required for insurance persistence tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := pgx.Identifier{"insurance_" + uuid.New().String()[:8]}.Sanitize()
	if _, err = admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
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
		_, _ = admin.Exec(context.Background(), "DROP SCHEMA "+schema+" CASCADE")
		admin.Close()
	})
	return ctx, pool
}

func migrated(t *testing.T) (context.Context, *pgxpool.Pool) {
	t.Helper()
	ctx, pool := newSchema(t)
	if err := database.RunMigrations(ctx, pool, migrationsDir); err != nil {
		t.Fatal(err)
	}
	return ctx, pool
}

func text(value string) *string { return &value }

func createPolicy(t *testing.T, ctx context.Context, repo *PolicyRepo, tenant uuid.UUID, change func(*domain.InsurancePolicy)) *domain.InsurancePolicy {
	t.Helper()
	policy := &domain.InsurancePolicy{ID: uuid.New(), TenantID: tenant, Name: "Elektronik", CoverageType: "equipment", IsActive: true}
	if change != nil {
		change(policy)
	}
	if err := repo.Create(ctx, policy); err != nil {
		t.Fatal(err)
	}
	return policy
}

func createClaim(t *testing.T, ctx context.Context, repo *ClaimRepo, policy *domain.InsurancePolicy, change func(*domain.InsuranceClaim)) *domain.InsuranceClaim {
	t.Helper()
	claim := &domain.InsuranceClaim{ID: uuid.New(), PolicyID: policy.ID, TenantID: policy.TenantID, Description: "Sturzschaden", DamageType: "damage", Status: domain.StatusReported}
	if change != nil {
		change(claim)
	}
	event := &domain.ClaimEvent{ID: uuid.New(), ClaimID: claim.ID, TenantID: claim.TenantID, ToStatus: claim.Status}
	if err := repo.Create(ctx, claim, event); err != nil {
		t.Fatal(err)
	}
	return claim
}

func TestMigrationKeepsExistingData(t *testing.T) {
	ctx, pool := newSchema(t)
	first := t.TempDir()
	content, err := os.ReadFile(filepath.Join(migrationsDir, "001_initial.sql"))
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(first, "001_initial.sql"), content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err = database.RunMigrations(ctx, pool, first); err != nil {
		t.Fatal(err)
	}
	tenant, policy, claim, device := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	if _, err = pool.Exec(ctx, `INSERT INTO insurance_policies (id, tenant_id, name, coverage_amount, premium, end_date) VALUES ($1, $2, 'Alt', 2000000000, NULL, '2026-12-31')`, policy, tenant); err != nil {
		t.Fatal(err)
	}
	// Older data may contain the same device twice.
	for range 2 {
		if _, err = pool.Exec(ctx, `INSERT INTO insured_equipment (policy_id, equipment_id, insured_value) VALUES ($1, $2, 5000)`, policy, device); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = pool.Exec(ctx, `INSERT INTO insurance_claims (id, policy_id, tenant_id, description, damage_amount) VALUES ($1, $2, $3, 'Altfall', 12345)`, claim, policy, tenant); err != nil {
		t.Fatal(err)
	}

	oddClaim := uuid.New()
	if _, err = pool.Exec(ctx, `INSERT INTO insurance_claims (id, policy_id, tenant_id, description, status) VALUES ($1, $2, $3, 'Altfall', 'approved')`, oddClaim, policy, tenant); err != nil {
		t.Fatal(err)
	}

	if err = database.RunMigrations(ctx, pool, migrationsDir); err != nil {
		t.Fatal(err)
	}
	if err = database.RunMigrations(ctx, pool, migrationsDir); err != nil {
		t.Fatalf("second start: %v", err)
	}
	stored, err := NewPolicyRepo(pool).GetByID(ctx, policy, tenant)
	if err != nil || stored.CoverageAmount != 2000000000 || stored.Premium != 0 || stored.EndDate == nil || *stored.EndDate != "2026-12-31" {
		t.Fatalf("policy changed: %+v %v", stored, err)
	}
	devices, total, err := NewEquipmentRepo(pool).ListByPolicy(ctx, policy, tenant, domain.EquipmentFilter{})
	if err != nil || total != 2 || len(devices) != 2 || devices[0].TenantID != tenant {
		t.Fatalf("assignments changed: %d %v", total, err)
	}
	claims := NewClaimRepo(pool)
	old, err := claims.GetByID(ctx, claim, tenant)
	if err != nil || old.Status != domain.StatusReported || old.DamageAmount != 12345 || old.DamageType != "other" {
		t.Fatalf("claim changed: %+v %v", old, err)
	}
	history, err := claims.History(ctx, claim, tenant)
	if err != nil || len(history) != 1 || history[0].ToStatus != domain.StatusReported || history[0].Notes == "" {
		t.Fatalf("missing marker for the taken over status: %+v %v", history, err)
	}
	history, err = claims.History(ctx, oddClaim, tenant)
	if err != nil || len(history) != 1 || history[0].ToStatus != domain.StatusReported || !strings.Contains(history[0].Notes, `"approved"`) {
		t.Fatalf("unknown status not traceable: %+v %v", history, err)
	}
}

func TestPolicyRoundTripAndTenantSeparation(t *testing.T) {
	ctx, pool := migrated(t)
	repo, tenant, stranger := NewPolicyRepo(pool), uuid.New(), uuid.New()
	policy := createPolicy(t, ctx, repo, tenant, func(p *domain.InsurancePolicy) {
		p.Provider, p.PolicyNumber, p.Notes = "Versicherer", "EL-1", "Notiz"
		p.CoverageAmount, p.Deductible, p.Premium = 5_000_000_000, 50_000, 120_000 // 50 Mio. Euro überschreiten INTEGER
		p.StartDate, p.EndDate = text("2026-01-01"), text("2026-12-31")
	})

	stored, err := repo.GetByID(ctx, policy.ID, tenant)
	if err != nil || stored.CoverageAmount != 5_000_000_000 || *stored.StartDate != "2026-01-01" || *stored.EndDate != "2026-12-31" || stored.PolicyNumber != "EL-1" {
		t.Fatalf("policy not restored: %+v %v", stored, err)
	}
	stored.IsActive, stored.EndDate, stored.Premium = false, nil, 99_900
	if err = repo.Update(ctx, stored); err != nil {
		t.Fatal(err)
	}
	changed, err := repo.GetByID(ctx, policy.ID, tenant)
	if err != nil || changed.IsActive || changed.EndDate != nil || changed.Premium != 99_900 {
		t.Fatalf("change not stored: %+v %v", changed, err)
	}

	if _, err = repo.GetByID(ctx, policy.ID, stranger); !errors.Is(err, domain.ErrPolicyNotFound) {
		t.Fatalf("foreign read: %v", err)
	}
	changed.TenantID = stranger
	if err = repo.Update(ctx, changed); !errors.Is(err, domain.ErrPolicyNotFound) {
		t.Fatalf("foreign write: %v", err)
	}
	if items, total, listErr := repo.List(ctx, stranger, domain.PolicyFilter{}); listErr != nil || total != 0 || len(items) != 0 {
		t.Fatalf("foreign list: %d %v", total, listErr)
	}
}

func TestInsuredEquipmentAssignment(t *testing.T) {
	ctx, pool := migrated(t)
	policies, repo, tenant, stranger := NewPolicyRepo(pool), NewEquipmentRepo(pool), uuid.New(), uuid.New()
	policy, device := createPolicy(t, ctx, policies, tenant, nil), uuid.New()
	assignment := func(tenantID uuid.UUID) *domain.InsuredEquipment {
		return &domain.InsuredEquipment{ID: uuid.New(), PolicyID: policy.ID, TenantID: tenantID, EquipmentID: device, EquipmentName: "Mischpult", InsuredValue: 3_000_000_000}
	}

	// Simultaneous assignments of the same device create exactly one row.
	results := make(chan error, 6)
	var workers sync.WaitGroup
	for range cap(results) {
		workers.Add(1)
		go func() { defer workers.Done(); results <- repo.Add(ctx, assignment(tenant)) }()
	}
	workers.Wait()
	close(results)
	stored := 0
	for err := range results {
		if err == nil {
			stored++
		} else if !errors.Is(err, domain.ErrEquipmentInsured) {
			t.Fatal(err)
		}
	}
	if stored != 1 {
		t.Fatalf("stored %d times", stored)
	}
	if err := repo.Add(ctx, assignment(stranger)); !errors.Is(err, domain.ErrPolicyNotFound) {
		t.Fatalf("foreign assignment: %v", err)
	}
	items, total, err := repo.ListByPolicy(ctx, policy.ID, tenant, domain.EquipmentFilter{})
	if err != nil || total != 1 || items[0].EquipmentName != "Mischpult" || items[0].InsuredValue != 3_000_000_000 {
		t.Fatalf("list: %+v %v", items, err)
	}
	if err = repo.Remove(ctx, items[0].ID, policy.ID, stranger); !errors.Is(err, domain.ErrInsuredNotFound) {
		t.Fatalf("foreign removal: %v", err)
	}
	if err = repo.Remove(ctx, items[0].ID, policy.ID, tenant); err != nil {
		t.Fatal(err)
	}
	if _, total, err = repo.ListByPolicy(ctx, policy.ID, tenant, domain.EquipmentFilter{}); err != nil || total != 0 {
		t.Fatalf("still assigned: %d %v", total, err)
	}
}

func TestClaimWorkflowHistoryAndTenantSeparation(t *testing.T) {
	ctx, pool := migrated(t)
	repo, tenant, stranger := NewClaimRepo(pool), uuid.New(), uuid.New()
	policy := createPolicy(t, ctx, NewPolicyRepo(pool), tenant, nil)
	device, project, user := uuid.New(), uuid.New(), uuid.New()
	claim := createClaim(t, ctx, repo, policy, func(c *domain.InsuranceClaim) {
		c.EquipmentID, c.EquipmentName, c.ProjectID, c.ProjectName = &device, "Mischpult", &project, "Stadtfest"
		c.IncidentDate, c.DamageAmount, c.CreatedBy = text("2026-03-29"), 3_000_000_000, &user
	})

	foreign := *claim
	foreign.ID, foreign.TenantID = uuid.New(), stranger
	event := &domain.ClaimEvent{ID: uuid.New(), ClaimID: foreign.ID, TenantID: stranger, ToStatus: domain.StatusReported}
	if err := repo.Create(ctx, &foreign, event); !errors.Is(err, domain.ErrPolicyNotFound) {
		t.Fatalf("claim on foreign policy: %v", err)
	}

	stale, err := repo.GetByID(ctx, claim.ID, tenant)
	if err != nil || *stale.IncidentDate != "2026-03-29" || stale.EquipmentName != "Mischpult" || stale.ProjectName != "Stadtfest" || stale.DamageAmount != 3_000_000_000 {
		t.Fatalf("claim not restored: %+v %v", stale, err)
	}
	value := func(v int64) *int64 { return &v }
	for _, step := range []domain.Transition{
		{To: domain.StatusAssessed}, {To: domain.StatusRejected, Notes: "Unterlagen fehlen"}, {To: domain.StatusAssessed, Notes: "Widerspruch"},
		{To: domain.StatusDocumented}, {To: domain.StatusRepairApproved}, {To: domain.StatusClaimSubmitted, Amount: value(2_500_000_000)},
		{To: domain.StatusClaimApproved, Amount: value(2_400_000_000)}, {To: domain.StatusClosed, Amount: value(2_400_000_000)},
	} {
		entry, applyErr := claim.Apply(step, time.Now().UTC())
		if applyErr != nil {
			t.Fatal(applyErr)
		}
		entry.ChangedBy, entry.ChangedByEmail = &user, "lager@example.invalid"
		if err = repo.ChangeStatus(ctx, claim, entry); err != nil {
			t.Fatal(err)
		}
	}
	stored, err := repo.GetByID(ctx, claim.ID, tenant)
	if err != nil || stored.Status != domain.StatusClosed || *stored.ApprovedAmount != 2_400_000_000 || *stored.PaidAmount != 2_400_000_000 || stored.ResolvedAt == nil || stored.RejectionReason != "" {
		t.Fatalf("workflow not stored: %+v %v", stored, err)
	}
	history, err := repo.History(ctx, claim.ID, tenant)
	if err != nil || len(history) != 9 || history[2].Notes != "Unterlagen fehlen" || *history[8].Amount != 2_400_000_000 || history[8].ChangedByEmail != "lager@example.invalid" {
		t.Fatalf("history incomplete: %+v %v", history, err)
	}

	// A decision based on an outdated status changes neither claim nor history.
	entry, err := stale.Apply(domain.Transition{To: domain.StatusAssessed}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err = repo.ChangeStatus(ctx, stale, entry); !errors.Is(err, domain.ErrClaimChanged) {
		t.Fatalf("outdated transition: %v", err)
	}
	if err = repo.Update(ctx, stale); !errors.Is(err, domain.ErrClaimChanged) {
		t.Fatalf("outdated update: %v", err)
	}
	if after, _ := repo.History(ctx, claim.ID, tenant); len(after) != len(history) {
		t.Fatal("rejected transition was recorded")
	}

	if _, err = repo.GetByID(ctx, claim.ID, stranger); !errors.Is(err, domain.ErrClaimNotFound) {
		t.Fatalf("foreign read: %v", err)
	}
	if events, historyErr := repo.History(ctx, claim.ID, stranger); historyErr != nil || len(events) != 0 {
		t.Fatalf("foreign history: %d %v", len(events), historyErr)
	}
	if items, total, listErr := repo.List(ctx, tenant, domain.ClaimFilter{PolicyID: &policy.ID, Status: domain.StatusClosed}); listErr != nil || total != 1 || len(items) != 1 {
		t.Fatalf("filtered list: %d %v", total, listErr)
	}
}

func TestSummaryUsesStoredAmounts(t *testing.T) {
	ctx, pool := migrated(t)
	policies, claims, devices, tenant := NewPolicyRepo(pool), NewClaimRepo(pool), NewEquipmentRepo(pool), uuid.New()
	term := func(start, end string, active bool, premium int64) func(*domain.InsurancePolicy) {
		return func(p *domain.InsurancePolicy) {
			p.StartDate, p.EndDate, p.IsActive, p.Premium = text(start), text(end), active, premium
		}
	}
	running := createPolicy(t, ctx, policies, tenant, term("2026-01-01", "2027-06-30", true, 100_000))
	expiring := createPolicy(t, ctx, policies, tenant, term("2026-01-01", "2026-06-15", true, 20_000)) // letzter Tag zählt noch
	createPolicy(t, ctx, policies, tenant, term("2025-01-01", "2026-06-14", true, 1))                  // gestern abgelaufen
	createPolicy(t, ctx, policies, tenant, term("2026-07-01", "2027-06-30", true, 1))                  // beginnt erst
	createPolicy(t, ctx, policies, tenant, term("2026-01-01", "2026-12-31", false, 1))                 // beendet
	createPolicy(t, ctx, policies, uuid.New(), term("2026-01-01", "2026-12-31", true, 1))              // anderer Mandant
	device := uuid.New()
	for _, policy := range []*domain.InsurancePolicy{running, expiring} {
		if err := devices.Add(ctx, &domain.InsuredEquipment{ID: uuid.New(), PolicyID: policy.ID, TenantID: tenant, EquipmentID: device}); err != nil {
			t.Fatal(err)
		}
	}
	damage := func(date string, amount int64) func(*domain.InsuranceClaim) {
		return func(c *domain.InsuranceClaim) { c.IncidentDate, c.DamageAmount = text(date), amount }
	}
	createClaim(t, ctx, claims, running, damage("2026-01-01", 70_000))
	createClaim(t, ctx, claims, running, damage("2025-12-31", 5))
	approved := createClaim(t, ctx, claims, running, damage("2026-05-01", 30_000))
	closed := createClaim(t, ctx, claims, running, damage("2025-05-01", 7))
	if _, err := pool.Exec(ctx, `UPDATE insurance_claims SET status = 'claim_approved', approved_amount = 25000 WHERE id = $1`, approved.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE insurance_claims SET status = 'closed', approved_amount = 7, paid_amount = 6, resolved_at = '2026-02-01T10:00:00Z' WHERE id = $1`, closed.ID); err != nil {
		t.Fatal(err)
	}

	summary, err := policies.Summary(ctx, tenant, "2026-06-15")
	want := domain.Summary{PoliciesTotal: 5, PoliciesActive: 2, PoliciesExpiring: 1, PoliciesExpired: 1, AnnualPremium: 120_000, InsuredEquipment: 1,
		ClaimsOpen: 3, ClaimsReported: 2, ClaimsThisYear: 2, DamageThisYear: 100_000, ApprovedOutstanding: 25_000, PaidThisYear: 6}
	if err != nil || *summary != want {
		t.Fatalf("got  %+v\nwant %+v\n%v", summary, want, err)
	}
}
