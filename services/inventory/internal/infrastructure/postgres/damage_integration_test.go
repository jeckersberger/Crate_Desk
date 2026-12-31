package postgres

import (
	"context"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func (f *rentalFixture) damages(t *testing.T, want ...uuid.UUID) []domain.OpenDamage {
	t.Helper()
	got, err := f.repo.OpenDamages(context.Background(), f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]uuid.UUID, 0, len(got))
	for _, d := range got {
		ids = append(ids, d.OperationID)
	}
	if !slices.Equal(ids, want) && len(ids)+len(want) > 0 {
		t.Fatalf("open damage: %v, want %v", ids, want)
	}
	return got
}

func (f *rentalFixture) damagedReturn(t *testing.T, quantity int, notes string) uuid.UUID {
	t.Helper()
	c := f.command(rental.Checkin, quantity)
	c.Disposition, c.Notes = rental.Damaged, notes
	f.must(t, c)
	return c.OperationID
}

func (f *rentalFixture) repaired(t *testing.T, quantity int) {
	t.Helper()
	f.mustStock(t, f.repair(t, quantity))
}

func TestOpenDamageListsReturnsAndWarehouseReportsUntilATaskExists(t *testing.T) {
	f := rentalTest(t, 10)
	f.must(t, f.command(rental.Allocate, 5))
	f.must(t, f.command(rental.Checkout, 5))
	good := f.command(rental.Checkin, 1)
	good.Disposition = rental.Serviceable
	f.must(t, good)
	f.damages(t)

	returned := f.damagedReturn(t, 2, "Fader klemmt")
	block := f.warehouse(t, rental.BlockStock, 1, nil)
	f.mustWarehouse(t, block)
	list := f.damages(t, block.OperationID, returned)
	if d := list[1]; d.Origin != domain.DamageFromReturn || d.Quantity != 2 || d.Notes != "Fader klemmt" || d.EquipmentID != f.equipment || d.EquipmentName != "Rental test" || d.ProjectID == nil || *d.ProjectID != f.project || d.ReportedAt.IsZero() {
		t.Fatalf("return: %+v", d)
	}
	if d := list[0]; d.Origin != domain.DamageFromWarehouse || d.Quantity != 1 || d.Notes != block.Reason || d.ProjectID != nil {
		t.Fatalf("warehouse: %+v", d)
	}
	if other, err := f.repo.OpenDamages(context.Background(), uuid.New()); err != nil || len(other) != 0 {
		t.Fatalf("foreign tenant: %v %v", other, err)
	}

	f.hold(t, returned, domain.HoldRepair, 2)
	f.damages(t, block.OperationID)
	// The finished repair stays settled, also before its stock is back.
	f.release(t, returned)
	f.damages(t, block.OperationID)
	f.repaired(t, 2)
	f.damages(t, block.OperationID)
	f.repaired(t, 1)
	f.damages(t)
}

func TestOpenDamageFollowsTheBlockedStock(t *testing.T) {
	f := rentalTest(t, 10)
	f.must(t, f.command(rental.Allocate, 6))
	f.must(t, f.command(rental.Checkout, 6))
	first := f.damagedReturn(t, 3, "")
	second := f.damagedReturn(t, 2, "")
	f.damages(t, second, first)
	// Two units were put back without a task: the older report shrinks.
	f.repaired(t, 2)
	if list := f.damages(t, second, first); list[0].Quantity != 2 || list[1].Quantity != 1 {
		t.Fatalf("quantities: %+v", list)
	}
	// A repair reported by hand covers blocked units as well.
	manual := uuid.New()
	f.hold(t, manual, domain.HoldRepair, 1)
	f.damages(t, second)
	f.release(t, manual)
	f.damages(t, second, first)
	// An open repair keeps its units, the other report keeps the rest.
	f.hold(t, first, domain.HoldRepair, 1)
	f.damages(t, second)
}
