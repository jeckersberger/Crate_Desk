package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func raw(value string) json.RawMessage { return json.RawMessage(value) }

// The device and type forms send null for fields the user left empty.
func TestMasterdataCreateAcceptsEmptyOptionalFields(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	var command domain.CreateEquipmentCommand
	body := fmt.Sprintf(`{"operation_id":%q,"equipment":{"name":"LED PAR 64","quantity_total":8,"rental_price_day":1200,"rental_price_week":0,"replacement_value":0,"purchase_price":0,"category_id":null,"equipment_type_id":null,"sku":null,"barcode":"","serial_number":null,"description":null,"manufacturer":null,"model":null,"notes":null,"purchase_date":null,"weight_grams":null,"width_mm":null,"height_mm":null,"depth_mm":null,"custom_fields":null}}`, uuid.New())
	if err := json.Unmarshal([]byte(body), &command); err != nil {
		t.Fatal(err)
	}
	created, err := f.repo.CreateEquipmentCommand(ctx, f.tenant, f.actor, command)
	if err != nil || created.Equipment.Barcode == "" {
		t.Fatalf("empty optional fields rejected: %+v %v", created, err)
	}
	var stored string
	if err := f.pool.QueryRow(ctx, `SELECT custom_fields::text FROM equipment WHERE id=$1`, created.Equipment.ID).Scan(&stored); err != nil || stored != "{}" {
		t.Fatalf("custom_fields stored as %q %v", stored, err)
	}
	kind, err := f.repo.CreateTypeCommand(ctx, f.tenant, f.actor, domain.CreateTypeCommand{OperationID: uuid.New(),
		Type: domain.TypeInput{Name: "PAR", Specifications: raw(`{"manufacturer":null,"tags":null,"weight_grams":null,"custom_fields":null}`)}, InitialItems: &domain.ItemBatch{Count: 1}})
	if err != nil || len(kind.Items) != 1 {
		t.Fatalf("type with empty optional fields rejected: %+v %v", kind, err)
	}
	for _, value := range []string{`[]`, `"text"`, `1`} {
		command.OperationID, command.Equipment.CustomFields = uuid.New(), raw(value)
		if _, err := f.repo.CreateEquipmentCommand(ctx, f.tenant, f.actor, command); err == nil {
			t.Fatalf("custom_fields %s accepted", value)
		}
	}
}

func TestMasterdataCreateReplayBarcodeTypeItemsAndMetadata(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	firstCode := fmt.Sprintf("%s-%04d-00001", companyPrefix(f.tenant), time.Now().UTC().Year())
	if _, err := f.pool.Exec(ctx, `UPDATE equipment SET barcode=$2 WHERE id=$1`, f.equipment, firstCode); err != nil {
		t.Fatal(err)
	}
	create := domain.CreateEquipmentCommand{OperationID: uuid.New(), Equipment: domain.EquipmentInput{Name: "  Tripod  ", QuantityTotal: 3, RentalPriceDay: 1250, RentalPriceWeek: 5200, ReplacementValue: 80000, PurchasePrice: 30000, CustomFields: raw(`{"owner":"warehouse"}`)}}
	created, err := f.repo.CreateEquipmentCommand(ctx, f.tenant, f.actor, create)
	if err != nil {
		t.Fatal(err)
	}
	if created.Action != "create_equipment" || created.Equipment == nil || created.Equipment.Name != "Tripod" || created.Equipment.QuantityTotal != 3 || created.Equipment.QuantityAvailable != 3 || created.Equipment.RFIDTag != "" || !strings.HasSuffix(created.Equipment.Barcode, "-00002") {
		t.Fatalf("create receipt %+v", created)
	}
	stored, err := NewEquipmentRepo(f.pool).GetByID(ctx, created.Equipment.ID, f.tenant)
	if err != nil || stored.Barcode != created.Equipment.Barcode || stored.PurchasePrice != 30000 {
		t.Fatalf("persisted %+v %v", stored, err)
	}
	metadata := domain.MetadataCommand{OperationID: uuid.New(), ExpectedUpdatedAt: created.Equipment.UpdatedAt.Format(time.RFC3339Nano), Changes: map[string]json.RawMessage{"purchase_price": raw(`31000`), "width_mm": raw(`123`), "custom_fields": raw(`{"owner":"front"}`)}}
	edited, err := f.repo.UpdateEquipmentMetadataCommand(ctx, f.tenant, f.actor, created.Equipment.ID, metadata)
	if err != nil || edited.After.PurchasePrice != 31000 || edited.After.WidthMM == nil || *edited.After.WidthMM != 123 || edited.After.UpdatedAt.Equal(edited.Before.UpdatedAt) {
		t.Fatalf("metadata %+v %v", edited, err)
	}
	replayed, err := f.repo.CreateEquipmentCommand(ctx, f.tenant, f.actor, create)
	a, _ := json.Marshal(created)
	b, _ := json.Marshal(replayed)
	if err != nil || string(a) != string(b) {
		t.Fatalf("create replay changed: %s %s %v", a, b, err)
	}
	changed := create
	changed.Equipment.Name = "Other"
	_, err = f.repo.CreateEquipmentCommand(ctx, f.tenant, f.actor, changed)
	requireConflict(t, err)
	_, err = f.repo.CreateEquipmentCommand(ctx, f.tenant, uuid.New(), create)
	requireConflict(t, err)
	_, err = f.repo.UpdateEquipmentMetadataCommand(ctx, f.tenant, f.actor, created.Equipment.ID, domain.MetadataCommand{OperationID: uuid.New(), ExpectedUpdatedAt: metadata.ExpectedUpdatedAt, Changes: map[string]json.RawMessage{"name": raw(`"Stale"`)}})
	requireConflict(t, err)
	clear := domain.MetadataCommand{OperationID: uuid.New(), ExpectedUpdatedAt: edited.After.UpdatedAt.Format(time.RFC3339Nano), Changes: map[string]json.RawMessage{"width_mm": raw(`null`), "custom_fields": raw(`null`)}}
	cleared, err := f.repo.UpdateEquipmentMetadataCommand(ctx, f.tenant, f.actor, created.Equipment.ID, clear)
	if err != nil || cleared.After.WidthMM != nil || len(cleared.After.CustomFields) != 0 || cleared.After.PurchasePrice != 31000 {
		t.Fatalf("null clear %+v %v", cleared, err)
	}
	barcodeEdit := domain.MetadataCommand{OperationID: uuid.New(), ExpectedUpdatedAt: cleared.After.UpdatedAt.Format(time.RFC3339Nano), Changes: map[string]json.RawMessage{"barcode": raw(`"  FRONT-123  "`)}}
	barcodeResult, err := f.repo.UpdateEquipmentMetadataCommand(ctx, f.tenant, f.actor, created.Equipment.ID, barcodeEdit)
	if err != nil || barcodeResult.After.Barcode != "FRONT-123" {
		t.Fatalf("trimmed barcode %+v %v", barcodeResult, err)
	}
	resolved, err := NewEquipmentRepo(f.pool).GetByBarcode(ctx, f.tenant, "FRONT-123")
	if err != nil || resolved.ID != created.Equipment.ID {
		t.Fatalf("scanner barcode lookup %+v %v", resolved, err)
	}
	_, err = f.repo.UpdateEquipmentMetadataCommand(ctx, f.tenant, f.actor, created.Equipment.ID, domain.MetadataCommand{OperationID: uuid.New(), ExpectedUpdatedAt: barcodeResult.After.UpdatedAt.Format(time.RFC3339Nano), Changes: map[string]json.RawMessage{"barcode": raw(`"   "`)}})
	requireConflict(t, err)

	typeCreate := domain.CreateTypeCommand{OperationID: uuid.New(), Type: domain.TypeInput{Name: "LED Spot", DefaultRentalPriceDay: 3000, DefaultRentalPriceWeek: 15000, DefaultReplacementValue: 90000, Specifications: raw(`{"manufacturer":"Acme","model":"X1","sku_prefix":"LED","tags":["stage"],"weight_grams":2500,"width_mm":300,"custom_fields":{"color":"black"}}`)}, InitialItems: &domain.ItemBatch{Count: 2}}
	typeResult, err := f.repo.CreateTypeCommand(ctx, f.tenant, f.actor, typeCreate)
	if err != nil {
		t.Fatal(err)
	}
	if typeResult.EquipmentType == nil || typeResult.EquipmentType.ItemCount != 2 || len(typeResult.Items) != 2 || typeResult.Items[0].QuantityTotal != 1 || typeResult.Items[0].Manufacturer != "Acme" || typeResult.Items[0].SKU != "LED-1" || typeResult.Items[0].WeightGrams == nil || *typeResult.Items[0].WeightGrams != 2500 || !strings.Contains(string(typeResult.Items[0].CustomFields), `"tags":["stage"]`) {
		t.Fatalf("type receipt %+v", typeResult)
	}
	var auditItemID uuid.UUID
	var auditItemCount int
	if err := f.pool.QueryRow(ctx, `SELECT details->'equipment'->>'id', COALESCE(jsonb_array_length(COALESCE(details->'items','[]'::jsonb)),0) FROM equipment_history WHERE tenant_id=$1 AND equipment_id=$2 AND action='inventory.created'`, f.tenant, typeResult.Items[0].ID).Scan(&auditItemID, &auditItemCount); err != nil || auditItemID != typeResult.Items[0].ID || auditItemCount != 0 {
		t.Fatalf("per-item audit should contain only its own snapshot: %s count=%d err=%v", auditItemID, auditItemCount, err)
	}
	readType, err := NewEquipmentTypeRepo(f.pool).GetByID(ctx, typeResult.EquipmentType.ID, f.tenant)
	if err != nil || readType.ItemCount != 2 || readType.StatusSummary["available"] != 2 {
		t.Fatalf("type counts %+v %v", readType, err)
	}
	filter := domain.EquipmentFilter{TypeID: &readType.ID, Page: 1, PerPage: 20}
	filtered, total, err := NewEquipmentRepo(f.pool).List(ctx, f.tenant, filter)
	if err != nil || total != 2 || len(filtered) != 2 {
		t.Fatalf("type filter %d %v %v", total, filtered, err)
	}
	add := domain.AddTypeItemsCommand{OperationID: uuid.New(), ExpectedUpdatedAt: readType.UpdatedAt.Format(time.RFC3339Nano), Items: domain.ItemBatch{Count: 1}}
	added, err := f.repo.AddTypeItemsCommand(ctx, f.tenant, f.actor, readType.ID, add)
	if err != nil || len(added.Items) != 1 || added.Items[0].Name != "LED Spot 3" || !added.UpdatedAt.After(readType.UpdatedAt) {
		t.Fatalf("add %+v %v", added, err)
	}
	_, err = f.repo.AddTypeItemsCommand(ctx, f.tenant, f.actor, readType.ID, domain.AddTypeItemsCommand{OperationID: uuid.New(), ExpectedUpdatedAt: add.ExpectedUpdatedAt, Items: domain.ItemBatch{Count: 1}})
	requireConflict(t, err)
	counted, err := NewEquipmentTypeRepo(f.pool).GetByID(ctx, readType.ID, f.tenant)
	if err != nil || counted.ItemCount != 3 {
		t.Fatalf("updated type count %+v %v", counted, err)
	}
	if err := f.pool.QueryRow(ctx, `SELECT details->'equipment'->>'id', COALESCE(jsonb_array_length(COALESCE(details->'items','[]'::jsonb)),0) FROM equipment_history WHERE tenant_id=$1 AND equipment_id=$2 AND action='inventory.created'`, f.tenant, added.Items[0].ID).Scan(&auditItemID, &auditItemCount); err != nil || auditItemID != added.Items[0].ID || auditItemCount != 0 {
		t.Fatalf("added per-item audit should contain only its own snapshot: %s count=%d err=%v", auditItemID, auditItemCount, err)
	}
}

func TestBundleItemsRequireSameTenantEquipmentType(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	repo := NewBundleRepo(f.pool)
	localCategory, foreignCategory, foreignTenant := uuid.New(), uuid.New(), uuid.New()
	if _, err := f.pool.Exec(ctx, `INSERT INTO categories(id,tenant_id,name) VALUES ($1,$2,'Local category'),($3,$4,'Foreign category')`, localCategory, f.tenant, foreignCategory, foreignTenant); err != nil {
		t.Fatal(err)
	}
	invalidBundle := &domain.Bundle{ID: uuid.New(), TenantID: f.tenant, Name: "Foreign category set", CategoryID: &foreignCategory, IsActive: true}
	if err := repo.Create(ctx, invalidBundle); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("cross-tenant category accepted on create: %v", err)
	}
	bundle := &domain.Bundle{ID: uuid.New(), TenantID: f.tenant, Name: "PA Set", IsActive: true}
	if err := repo.Create(ctx, bundle); err != nil {
		t.Fatal(err)
	}
	bundle.CategoryID = &localCategory
	if err := repo.Update(ctx, bundle); err != nil {
		t.Fatalf("same-tenant category rejected: %v", err)
	}
	bundle.CategoryID = &foreignCategory
	if err := repo.Update(ctx, bundle); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("cross-tenant category accepted on update: %v", err)
	}
	localType, foreignType := uuid.New(), uuid.New()
	if _, err := f.pool.Exec(ctx, `INSERT INTO equipment_types(id,tenant_id,name) VALUES ($1,$2,'Local speaker'),($3,$4,'Foreign speaker')`, localType, f.tenant, foreignType, foreignTenant); err != nil {
		t.Fatal(err)
	}
	local := &domain.BundleItem{ID: uuid.New(), BundleID: bundle.ID, EquipmentTypeID: localType, Quantity: 2}
	if err := repo.AddItem(ctx, local); err != nil {
		t.Fatalf("same-tenant type rejected: %v", err)
	}
	stored, err := repo.GetByID(ctx, bundle.ID, f.tenant)
	if err != nil || len(stored.Items) != 1 || stored.Items[0].EquipmentTypeName != "Local speaker" {
		t.Fatalf("bundle item name missing: %+v %v", stored, err)
	}
	foreign := &domain.BundleItem{ID: uuid.New(), BundleID: bundle.ID, EquipmentTypeID: foreignType, Quantity: 1}
	if err := repo.AddItem(ctx, foreign); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("cross-tenant type accepted: %v", err)
	}
	otherBundle := &domain.Bundle{ID: uuid.New(), TenantID: f.tenant, Name: "Other set", IsActive: true}
	if err := repo.Create(ctx, otherBundle); err != nil {
		t.Fatal(err)
	}
	if err := repo.RemoveItem(ctx, local.ID, f.tenant, otherBundle.ID); !errors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("item removed through wrong bundle route: %v", err)
	}
	stored, err = repo.GetByID(ctx, bundle.ID, f.tenant)
	if err != nil || len(stored.Items) != 1 {
		t.Fatalf("wrong-bundle removal changed original: %+v %v", stored, err)
	}
	if err := repo.RemoveItem(ctx, local.ID, f.tenant, bundle.ID); err != nil {
		t.Fatalf("correct bundle removal failed: %v", err)
	}
}

func TestMasterdataTypeItemsRollbackIncludesJournalAndBarcode(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	_, err := f.pool.Exec(ctx, `CREATE FUNCTION reject_second_masterdata_item() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.name='Rollback fixture 2' THEN RAISE EXCEPTION 'injected second item failure'; END IF; RETURN NEW; END $$`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.pool.Exec(ctx, `CREATE TRIGGER reject_second_masterdata_item BEFORE INSERT ON equipment FOR EACH ROW EXECUTE FUNCTION reject_second_masterdata_item()`)
	if err != nil {
		t.Fatal(err)
	}
	command := domain.CreateTypeCommand{OperationID: uuid.New(), Type: domain.TypeInput{Name: "Rollback fixture"}, InitialItems: &domain.ItemBatch{Count: 2}}
	_, err = f.repo.CreateTypeCommand(ctx, f.tenant, f.actor, command)
	if err == nil {
		t.Fatal("expected injected second item failure")
	}
	var types, items, operations, outbox, typeHistory, itemHistory, ranges int
	counts := []struct {
		query string
		value *int
	}{
		{`SELECT count(*) FROM equipment_types WHERE tenant_id=$1 AND name='Rollback fixture'`, &types},
		{`SELECT count(*) FROM equipment WHERE tenant_id=$1 AND name LIKE 'Rollback fixture %'`, &items},
		{`SELECT count(*) FROM rental_operations WHERE tenant_id=$1 AND operation_id=$2`, &operations},
		{`SELECT count(*) FROM rental_outbox WHERE tenant_id=$1 AND operation_id=$2`, &outbox},
		{`SELECT count(*) FROM equipment_type_history WHERE tenant_id=$1`, &typeHistory},
		{`SELECT count(*) FROM equipment_history WHERE tenant_id=$1 AND action='inventory.created'`, &itemHistory},
		{`SELECT count(*) FROM barcode_ranges WHERE tenant_id=$1`, &ranges},
	}
	for _, check := range counts {
		arguments := []any{f.tenant}
		if strings.Contains(check.query, "$2") {
			arguments = append(arguments, command.OperationID)
		}
		if err := f.pool.QueryRow(ctx, check.query, arguments...).Scan(check.value); err != nil {
			t.Fatal(err)
		}
	}
	if types != 0 || items != 0 || operations != 0 || outbox != 0 || typeHistory != 0 || itemHistory != 0 || ranges != 0 {
		t.Fatalf("partial write types=%d items=%d ops=%d outbox=%d type_history=%d item_history=%d ranges=%d", types, items, operations, outbox, typeHistory, itemHistory, ranges)
	}
}

func TestMasterdataForeignRefsAndTypeSpecsMerge(t *testing.T) {
	f := rentalTest(t, 1)
	ctx := context.Background()
	foreignTenant, foreignCategory := uuid.New(), uuid.New()
	if _, err := f.pool.Exec(ctx, `INSERT INTO categories(id,tenant_id,name) VALUES($1,$2,'Foreign')`, foreignCategory, foreignTenant); err != nil {
		t.Fatal(err)
	}
	_, err := f.repo.CreateEquipmentCommand(ctx, f.tenant, f.actor, domain.CreateEquipmentCommand{OperationID: uuid.New(), Equipment: domain.EquipmentInput{Name: "Foreign", QuantityTotal: 1, CategoryID: &foreignCategory}})
	if !apperrors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign category %v", err)
	}
	_, err = f.repo.CreateTypeCommand(ctx, f.tenant, f.actor, domain.CreateTypeCommand{OperationID: uuid.New(), Type: domain.TypeInput{Name: "Foreign", CategoryID: &foreignCategory}})
	if !apperrors.Is(err, apperrors.ErrNotFound) {
		t.Fatalf("foreign type category %v", err)
	}
	created, err := f.repo.CreateTypeCommand(ctx, f.tenant, f.actor, domain.CreateTypeCommand{OperationID: uuid.New(), Type: domain.TypeInput{Name: "Camera", Specifications: raw(`{"manufacturer":"Acme"}`)}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE equipment_types SET specifications=specifications||'{"legacy_key":"keep","custom_fields":null,"tags":["legacy"]}'::jsonb WHERE id=$1`, created.EquipmentType.ID); err != nil {
		t.Fatal(err)
	}
	current, err := NewEquipmentTypeRepo(f.pool).GetByID(ctx, created.EquipmentType.ID, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	edit := domain.MetadataCommand{OperationID: uuid.New(), ExpectedUpdatedAt: current.UpdatedAt.Format(time.RFC3339Nano), Changes: map[string]json.RawMessage{"model": raw(`"X2"`), "weight_grams": raw(`900`)}}
	result, err := f.repo.UpdateTypeMetadataCommand(ctx, f.tenant, f.actor, current.ID, edit)
	if err != nil {
		t.Fatalf("spec merge %+v %v", result, err)
	}
	var specs map[string]any
	if err := json.Unmarshal(result.After.Specifications, &specs); err != nil || specs["legacy_key"] != "keep" || specs["model"] != "X2" {
		t.Fatalf("spec merge %s %v", result.After.Specifications, err)
	}
	add := domain.AddTypeItemsCommand{OperationID: uuid.New(), ExpectedUpdatedAt: result.After.UpdatedAt.Format(time.RFC3339Nano), Items: domain.ItemBatch{Count: 1}}
	items, err := f.repo.AddTypeItemsCommand(ctx, f.tenant, f.actor, current.ID, add)
	if err != nil || items.Items[0].Model != "X2" || items.Items[0].WeightGrams == nil || *items.Items[0].WeightGrams != 900 || !strings.Contains(string(items.Items[0].CustomFields), `"tags":["legacy"]`) {
		t.Fatalf("spec inheritance %+v %v", items, err)
	}
}
