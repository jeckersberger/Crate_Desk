package postgres

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

func TestProjectOverviewIsShortAndTenantScoped(t *testing.T) {
	repo, p := testProjectDB(t)
	ctx := context.Background()
	customer := uuid.New()
	day := func(d int) *time.Time { v := time.Date(2026, 7, d, 0, 0, 0, 0, time.UTC); return &v }
	p.CustomerID, p.StartDate, p.EndDate, p.TeardownDate = &customer, day(10), day(12), day(13)
	if err := repo.Update(ctx, p); err != nil {
		t.Fatal(err)
	}
	list, err := repo.Overview(ctx, p.TenantID)
	if err != nil || len(list) != 1 {
		t.Fatalf("overview: %+v %v", list, err)
	}
	if got := list[0]; got.ID != p.ID || got.ProjectNumber != "LOCK-1" || got.StartDate != "2026-07-10" || got.EndDate != "2026-07-13" || *got.CustomerID != customer || got.Status != p.Status {
		t.Fatalf("overview: %+v", got)
	}
	if other, err := repo.Overview(ctx, uuid.New()); err != nil || len(other) != 0 {
		t.Fatalf("foreign tenant: %+v %v", other, err)
	}
}

func TestProjectViewsSortByWhatIsToBeDone(t *testing.T) {
	repo, p := testProjectDB(t)
	ctx := context.Background()
	if err := repo.Delete(ctx, p.ID, p.TenantID); err != nil {
		t.Fatal(err)
	}
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().In(berlin)
	day := func(offset int) *time.Time {
		v := time.Date(now.Year(), now.Month(), now.Day()+offset, 0, 0, 0, 0, time.UTC)
		return &v
	}
	add := func(name, status string, start, end, teardown *time.Time) {
		t.Helper()
		if err := repo.Create(ctx, &domain.Project{ID: uuid.New(), TenantID: p.TenantID, Name: name, ProjectNumber: name, Status: status, StartDate: start, EndDate: end, TeardownDate: teardown}); err != nil {
			t.Fatal(err)
		}
	}
	add("spaeter", domain.ProjectStatusConfirmed, day(20), day(21), nil)
	add("heute zu Ende", domain.ProjectStatusActive, day(-3), day(0), nil)
	add("Abbau laeuft", domain.ProjectStatusActive, day(-5), day(-1), day(1))
	add("ohne Termin", domain.ProjectStatusInquiry, nil, nil, nil)
	add("vorbei", domain.ProjectStatusConfirmed, day(-9), day(-1), nil)
	add("abrechnen", domain.ProjectStatusCompleted, day(-2), day(5), nil)
	add("fertig", domain.ProjectStatusInvoiced, day(-30), day(-29), nil)
	add("abgesagt", domain.ProjectStatusCancelled, day(3), day(4), nil)

	for view, want := range map[domain.ProjectView]string{
		domain.ProjectViewCurrent: "Abbau laeuft,heute zu Ende,spaeter,ohne Termin",
		domain.ProjectViewDue:     "abrechnen,vorbei",
		domain.ProjectViewDone:    "abgesagt,fertig",
	} {
		items, total, err := repo.List(ctx, p.TenantID, domain.ProjectFilter{Page: 1, PerPage: 20, View: view})
		var names []string
		for _, item := range items {
			names = append(names, item.Name)
		}
		if err != nil || strings.Join(names, ",") != want || total != int64(len(items)) {
			t.Fatalf("%s: %v (%d) %v", view, names, total, err)
		}
	}
	all, _, err := repo.List(ctx, p.TenantID, domain.ProjectFilter{Page: 1, PerPage: 20})
	if err != nil {
		t.Fatal(err)
	}
	wanted := []uuid.UUID{all[0].ID, all[3].ID, uuid.New()}
	if items, total, err := repo.List(ctx, p.TenantID, domain.ProjectFilter{Page: 1, PerPage: 20, IDs: wanted}); err != nil || total != 2 || items[0].ID != all[0].ID || items[1].ID != all[3].ID {
		t.Fatalf("ids: %v (%d) %v", items, total, err)
	}
	if items, _, err := repo.List(ctx, uuid.New(), domain.ProjectFilter{Page: 1, PerPage: 20, IDs: wanted}); err != nil || len(items) != 0 {
		t.Fatalf("foreign tenant reads projects by id: %v %v", items, err)
	}
	if counts, err := repo.Counts(ctx, p.TenantID); err != nil || counts != (domain.ProjectCounts{Current: 4, Due: 2, Done: 2, All: 8}) {
		t.Fatalf("counts: %+v %v", counts, err)
	}
}
