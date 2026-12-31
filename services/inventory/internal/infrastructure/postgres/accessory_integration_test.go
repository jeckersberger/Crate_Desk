package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func (f *rentalFixture) item(t *testing.T, tenant uuid.UUID, name string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := f.pool.Exec(context.Background(), `INSERT INTO equipment(id,tenant_id,name,status,condition,quantity_total,quantity_available,is_active) VALUES ($1,$2,$3,'available','operational',5,5,true)`, id, tenant, name); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestAccessoriesRejectCyclesAndForeignItems(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	set := func(owner, accessory uuid.UUID, quantity int, required bool) error {
		return f.repo.SetAccessory(ctx, f.tenant, f.actor, owner, accessory, domain.AccessoryRequest{Quantity: quantity, Required: required})
	}
	console, power, cable := f.item(t, f.tenant, "Pult"), f.item(t, f.tenant, "Netzteil"), f.item(t, f.tenant, "Kabel")
	stranger := uuid.New()
	foreign := f.item(t, stranger, "Fremdes Kabel")

	if err := errors.Join(set(console, power, 2, true), set(power, cable, 3, true), set(console, cable, 1, false)); err != nil {
		t.Fatal(err)
	}
	requireConflict(t, set(power, console, 1, true))
	requireConflict(t, set(cable, console, 1, false)) // over the power supply
	for _, quantity := range []int{0, -1, 1001} {
		if err := set(console, power, quantity, true); !isBadRequest(err) {
			t.Fatalf("quantity %d: %v", quantity, err)
		}
	}
	if err := set(console, console, 1, true); !isBadRequest(err) {
		t.Fatalf("own accessory: %v", err)
	}
	if err := set(console, foreign, 1, true); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign accessory: %v", err)
	}
	if err := f.repo.SetAccessory(ctx, stranger, f.actor, foreign, console, domain.AccessoryRequest{Quantity: 1}); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign owner: %v", err)
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO equipment_accessories(tenant_id,equipment_id,accessory_id,quantity,required) VALUES($1,$2,$3,1,true)`, f.tenant, console, foreign); err == nil {
		t.Fatal("the database accepted an accessory of another company")
	}

	direct, err := f.repo.Accessories(ctx, f.tenant, console)
	if err != nil || len(direct) != 2 || direct[0].Name != "Netzteil" || direct[0].Quantity != 2 || !direct[0].Required || direct[1].Name != "Kabel" || direct[1].Required {
		t.Fatalf("direct %+v %v", direct, err)
	}
	offer, err := f.repo.OfferedAccessories(ctx, f.tenant, console)
	if err != nil || len(offer) != 2 || offer[0].Name != "Kabel" || offer[0].Quantity != 6 || !offer[0].Required || offer[1].Quantity != 2 {
		t.Fatalf("offer %+v %v", offer, err)
	}
	for _, read := range []func(context.Context, uuid.UUID, uuid.UUID) ([]domain.Accessory, error){f.repo.Accessories, f.repo.OfferedAccessories} {
		if _, err := read(ctx, stranger, console); !errors.Is(err, apperrors.ErrNotFound) {
			t.Fatalf("foreign read: %v", err)
		}
	}
	if err := f.repo.RemoveAccessory(ctx, stranger, f.actor, console, power); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign removal: %v", err)
	}

	// Without the link the other direction becomes possible.
	if err := errors.Join(f.repo.RemoveAccessory(ctx, f.tenant, f.actor, console, power), set(power, console, 1, true)); err != nil {
		t.Fatal(err)
	}
	var audited int
	if err := f.pool.QueryRow(ctx, `SELECT COUNT(*) FROM equipment_history WHERE tenant_id=$1 AND user_id=$2 AND action IN ('accessory.set','accessory.removed')`, f.tenant, f.actor).Scan(&audited); err != nil || audited != 5 {
		t.Fatalf("%d history entries %v", audited, err)
	}
}

func TestParallelAccessoriesCannotCloseACycle(t *testing.T) {
	f := rentalTest(t, 5)
	for range 10 {
		a, b := f.item(t, f.tenant, "A"), f.item(t, f.tenant, "B")
		results := make(chan error, 2)
		for _, pair := range [][2]uuid.UUID{{a, b}, {b, a}} {
			go func() {
				results <- f.repo.SetAccessory(context.Background(), f.tenant, f.actor, pair[0], pair[1], domain.AccessoryRequest{Quantity: 1})
			}()
		}
		if first, second := <-results, <-results; (first == nil) == (second == nil) {
			t.Fatalf("both directions: %v / %v", first, second)
		}
	}
}

func TestShopFieldsAreOffUntilChanged(t *testing.T) {
	f := rentalTest(t, 5)
	ctx := context.Background()
	change := func(changes string) (*domain.Equipment, error) {
		current, err := NewEquipmentRepo(f.pool).GetByID(ctx, f.equipment, f.tenant)
		if err != nil {
			t.Fatal(err)
		}
		if changes == "" {
			return current, nil
		}
		raw := map[string]json.RawMessage{}
		if err := json.Unmarshal([]byte(changes), &raw); err != nil {
			t.Fatal(err)
		}
		receipt, err := f.repo.UpdateEquipmentMetadataCommand(ctx, f.tenant, f.actor, f.equipment, domain.MetadataCommand{OperationID: uuid.New(), ExpectedUpdatedAt: current.UpdatedAt.Format(time.RFC3339Nano), Changes: raw})
		return receipt.After, err
	}
	if e, _ := change(""); e.ShopVisible || e.ShopDescription != "" {
		t.Fatalf("existing item is public: %+v", e)
	}
	for _, bad := range []string{`{"shop_visible":null}`, `{"shop_visible":"ja"}`, `{"shop_description":5}`} {
		if _, err := change(bad); !isBadRequest(err) {
			t.Errorf("%s: %v", bad, err)
		}
	}
	if e, err := change(`{"shop_visible":true,"shop_description":"Für Feiern bis 100 Gäste"}`); err != nil || !e.ShopVisible || e.ShopDescription != "Für Feiern bis 100 Gäste" {
		t.Fatalf("%+v %v", e, err)
	}
	if e, err := change(`{"name":"Neu"}`); err != nil || !e.ShopVisible || e.ShopDescription == "" {
		t.Fatalf("other change lost the shop fields: %+v %v", e, err)
	}
	created, err := f.repo.CreateEquipmentCommand(ctx, f.tenant, f.actor, domain.CreateEquipmentCommand{OperationID: uuid.New(), Equipment: domain.EquipmentInput{Name: "Lampe", QuantityTotal: 1, ShopVisible: true, ShopDescription: "Hell"}})
	if err != nil || !created.Equipment.ShopVisible || created.Equipment.ShopDescription != "Hell" {
		t.Fatalf("%+v %v", created.Equipment, err)
	}
}
