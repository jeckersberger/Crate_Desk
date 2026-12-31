package postgres

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

// asks puts the fixture's equipment into a category with the given settings.
func (f *rentalFixture) asks(t *testing.T, clean bool, kinds ...string) {
	t.Helper()
	id := uuid.New()
	if kinds == nil {
		kinds = []string{}
	}
	f.exec(t, `INSERT INTO categories(id,tenant_id,name,reading_kinds,clean_after_return) VALUES($1,$2,'Bagger',$3,$4)`, id, f.tenant, kinds, clean)
	f.exec(t, `UPDATE equipment SET category_id=$1 WHERE tenant_id=$2 AND id=$3`, id, f.tenant, f.equipment)
}

func (f *rentalFixture) cleaning(t *testing.T) []domain.Cleaning {
	t.Helper()
	list, err := f.repo.OpenCleaning(context.Background(), f.tenant, &f.equipment)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestReturnedMaterialWaitsForCleaning(t *testing.T) {
	f, ctx := rentalTest(t, 5), context.Background()
	f.asks(t, true)
	f.must(t, f.command(rental.Allocate, 5))
	f.must(t, f.command(rental.Checkout, 5))
	if open := f.cleaning(t); len(open) != 0 {
		t.Fatalf("issue asks for cleaning: %+v", open)
	}
	back := f.command(rental.Checkin, 3)
	back.Disposition = rental.Serviceable
	f.must(t, back)
	f.must(t, back) // a repeated request adds nothing
	broken := f.command(rental.Checkin, 2)
	broken.Disposition = rental.Damaged
	f.must(t, broken)
	open := f.cleaning(t)
	if len(open) != 1 || open[0].Quantity != 3 || open[0].Cleaned != 0 || open[0].ProjectID == nil || *open[0].ProjectID != f.project {
		t.Fatalf("open cleaning: %+v", open)
	}

	// Planning is allowed, the issue waits.
	other := f.command(rental.Allocate, 2)
	next := uuid.New()
	other.ProjectID = &next
	f.must(t, other)
	issue := f.command(rental.Checkout, 2)
	issue.ProjectID = &next
	_, err := f.execute(issue)
	requireConflict(t, err)
	if !strings.Contains(err.Error(), "Reinigung") {
		t.Fatalf("reason is missing: %v", err)
	}
	for _, wrong := range []int{-1, 4} {
		if _, err = f.repo.SetCleaned(ctx, f.tenant, f.actor, open[0].ID, wrong); !isBadRequest(err) {
			t.Fatalf("cleaned %d of 3: %v", wrong, err)
		}
	}
	if _, err = f.repo.SetCleaned(ctx, uuid.New(), f.actor, open[0].ID, 2); err == nil {
		t.Fatal("another company changed the entry")
	}
	for range 2 {
		if c, err := f.repo.SetCleaned(ctx, f.tenant, f.actor, open[0].ID, 2); err != nil || c.Cleaned != 2 {
			t.Fatalf("partly cleaned: %+v %v", c, err)
		}
	}
	f.must(t, issue)
	if open = f.cleaning(t); len(open) != 1 || open[0].Cleaned != 2 {
		t.Fatalf("rest is lost: %+v", open)
	}
	var history int
	if err = f.pool.QueryRow(ctx, `SELECT COUNT(*) FROM equipment_history WHERE tenant_id=$1 AND equipment_id=$2 AND action='cleaning.updated'`, f.tenant, f.equipment).Scan(&history); err != nil || history != 1 {
		t.Fatalf("history: %d %v", history, err)
	}
}

func TestCategoriesWithoutCleaningStayUnchanged(t *testing.T) {
	f := rentalTest(t, 2)
	f.asks(t, false)
	f.must(t, f.command(rental.Allocate, 2))
	f.must(t, f.command(rental.Checkout, 2))
	back := f.command(rental.Checkin, 2)
	back.Disposition = rental.Serviceable
	f.must(t, back)
	if open := f.cleaning(t); len(open) != 0 {
		t.Fatalf("unexpected cleaning: %+v", open)
	}
}

func TestReadingsFollowIssueAndReturn(t *testing.T) {
	f, ctx := rentalTest(t, 1), context.Background()
	f.asks(t, false, "hours", "fuel")
	f.must(t, f.command(rental.Allocate, 1))
	add := func(kind, moment string, value float64, lower bool) (*domain.Reading, error) {
		in := domain.ReadingRequest{ID: uuid.New(), Kind: kind, Moment: moment, Value: value, Lower: lower}
		if moment != domain.ReadingManual {
			in.ProjectID = &f.project
		}
		return f.repo.AddReading(ctx, f.tenant, f.actor, f.equipment, in)
	}
	must := func(kind, moment string, value float64, lower bool) {
		t.Helper()
		if v, err := add(kind, moment, value, lower); err != nil || v.Value != value {
			t.Fatalf("%s %s %v: %+v %v", kind, moment, value, v, err)
		}
	}
	must("hours", "manual", 1200.5, false)
	must("hours", "checkout", 1201, false)
	must("fuel", "checkout", 100, false)
	must("fuel", "checkin", 60, false)
	_, err := add("hours", "checkin", 1200, false)
	requireConflict(t, err)
	must("hours", "checkin", 1213.5, false)
	must("hours", "checkin", 1212.5, true) // correction
	_, err = add("hours", "checkout", 1213, false)
	requireConflict(t, err)
	must("hours", "checkout", 1202, false) // late correction of the issue
	_, err = add("km", "manual", 5, false)
	requireConflict(t, err)
	if _, err = add("fuel", "manual", 101, false); !isBadRequest(err) {
		t.Fatalf("tank over 100 %%: %v", err)
	}

	devices, err := f.repo.ProjectReadings(ctx, f.tenant, f.project)
	if err != nil || len(devices) != 1 {
		t.Fatalf("project readings: %+v %v", devices, err)
	}
	d := devices[0]
	values := map[string]float64{}
	for _, v := range d.Readings {
		values[v.Moment+v.Kind] = v.Value
	}
	if len(d.Readings) != 4 || values["checkouthours"] != 1202 || values["checkinhours"] != 1212.5 || values["checkinfuel"] != 60 || d.Last["hours"] != 1200.5 || d.CheckedOut || d.Returned {
		t.Fatalf("device: %+v", d)
	}
	all, err := f.repo.Readings(ctx, f.tenant, f.equipment)
	if err != nil || len(all.Kinds) != 2 || len(all.Readings) != 5 {
		t.Fatalf("readings: %+v %v", all, err)
	}
	var stored int
	if err = f.pool.QueryRow(ctx, `SELECT COUNT(*) FROM equipment_readings WHERE tenant_id=$1`, f.tenant).Scan(&stored); err != nil || stored != 7 {
		t.Fatalf("corrected values are kept: %d %v", stored, err)
	}

	// The same request again is harmless; stock of several pieces has no meter.
	in := domain.ReadingRequest{ID: uuid.New(), Kind: "hours", Moment: "manual", Value: 1300}
	for range 2 {
		if _, err = f.repo.AddReading(ctx, f.tenant, f.actor, f.equipment, in); err != nil {
			t.Fatal(err)
		}
	}
	many := rentalTest(t, 3)
	many.asks(t, false, "hours")
	in.ID = uuid.New()
	_, err = many.repo.AddReading(ctx, many.tenant, many.actor, many.equipment, in)
	requireConflict(t, err)
}

func TestOwnFieldsAreFoundByValue(t *testing.T) {
	f, ctx := rentalTest(t, 1), context.Background()
	f.exec(t, `UPDATE equipment SET custom_fields='{"Kennzeichen":"N-XY 123"}' WHERE id=$1`, f.equipment)
	for text, want := range map[string]int64{"xy 123": 1, "Kennzeichen": 0} {
		_, total, err := NewEquipmentRepo(f.pool).List(ctx, f.tenant, domain.EquipmentFilter{Search: &text, Page: 1, PerPage: 10})
		if err != nil || total != want {
			t.Fatalf("search %q: %d %v", text, total, err)
		}
	}
}
