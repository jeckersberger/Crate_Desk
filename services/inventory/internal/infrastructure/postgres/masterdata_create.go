package postgres

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func equipmentFromInput(tenant uuid.UUID, in domain.EquipmentInput) (*domain.Equipment, error) {
	e := &domain.Equipment{
		ID: uuid.New(), TenantID: tenant, CategoryID: in.CategoryID, EquipmentTypeID: in.EquipmentTypeID,
		Name: strings.TrimSpace(in.Name), Description: in.Description, SKU: in.SKU,
		Barcode: strings.TrimSpace(in.Barcode), SerialNumber: in.SerialNumber,
		Status: domain.StatusAvailable, Condition: domain.ConditionOperational,
		QuantityTotal: in.QuantityTotal, QuantityAvailable: in.QuantityTotal,
		RentalPriceDay: in.RentalPriceDay, RentalPriceWeek: in.RentalPriceWeek,
		ReplacementValue: in.ReplacementValue, PurchasePrice: in.PurchasePrice,
		WeightGrams: in.WeightGrams, WidthMM: in.WidthMM, HeightMM: in.HeightMM, DepthMM: in.DepthMM,
		Manufacturer: in.Manufacturer, Model: in.Model, ImageURL: in.ImageURL,
		CustomFields: in.CustomFields, Notes: in.Notes, IsActive: true,
		Kind: in.Kind, Unit: strings.TrimSpace(in.Unit), MinimumStock: in.MinimumStock,
		ShopVisible: in.ShopVisible, ShopDescription: in.ShopDescription,
	}
	if in.PurchaseDate != nil {
		date, err := time.Parse("2006-01-02", *in.PurchaseDate)
		if err != nil {
			return nil, err
		}
		e.PurchaseDate = &date
	}
	if noJSON(e.CustomFields) {
		e.CustomFields = json.RawMessage(`{}`)
	}
	return e, nil
}

func (r *RentalRepo) CreateEquipmentCommand(ctx context.Context, tenant, actor uuid.UUID, c domain.CreateEquipmentCommand) (domain.CreateEquipmentReceipt, error) {
	var empty domain.CreateEquipmentReceipt
	if err := validateEquipmentInput(c.Equipment); err != nil {
		return empty, err
	}
	return executeMasterdata(ctx, r, tenant, actor, c.OperationID, uuid.Nil, "create_equipment", c, func(tx pgx.Tx) (domain.CreateEquipmentReceipt, error) {
		var receipt domain.CreateEquipmentReceipt
		if err := checkCategory(ctx, tx, tenant, c.Equipment.CategoryID); err != nil {
			return receipt, err
		}
		if err := checkType(ctx, tx, tenant, c.Equipment.EquipmentTypeID); err != nil {
			return receipt, err
		}
		e, err := equipmentFromInput(tenant, c.Equipment)
		if err != nil {
			return receipt, err
		}
		if e.Barcode == "" {
			e.Barcode, err = allocateBarcode(ctx, tx, tenant)
			if err != nil {
				return receipt, err
			}
		}
		if err := (&EquipmentRepo{pool: tx}).Create(ctx, e); err != nil {
			return receipt, err
		}
		receipt = domain.CreateEquipmentReceipt{OperationID: c.OperationID, Action: "create_equipment", ActorID: actor, AcceptedAt: time.Now().UTC(), Equipment: e}
		if err := equipmentAudit(ctx, tx, tenant, actor, e.ID, "inventory.created", receipt); err != nil {
			return receipt, err
		}
		return receipt, nil
	})
}

func (r *RentalRepo) CreateTypeCommand(ctx context.Context, tenant, actor uuid.UUID, c domain.CreateTypeCommand) (domain.TypeItemsReceipt, error) {
	var empty domain.TypeItemsReceipt
	if _, err := validateTypeInput(c.Type); err != nil {
		return empty, err
	}
	if c.InitialItems != nil {
		if err := validateItemBatch(*c.InitialItems); err != nil {
			return empty, err
		}
	}
	return executeMasterdata(ctx, r, tenant, actor, c.OperationID, uuid.Nil, "create_type", c, func(tx pgx.Tx) (domain.TypeItemsReceipt, error) {
		var receipt domain.TypeItemsReceipt
		if err := checkCategory(ctx, tx, tenant, c.Type.CategoryID); err != nil {
			return receipt, err
		}
		specifications := c.Type.Specifications
		if len(specifications) == 0 || string(specifications) == "null" {
			specifications = json.RawMessage(`{}`)
		}
		et, err := scanEquipmentType(tx.QueryRow(ctx, `INSERT INTO equipment_types(id,tenant_id,category_id,name,description,default_rental_price_day,default_rental_price_week,default_replacement_value,specifications,is_active) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,true) RETURNING `+equipmentTypeColumns,
			uuid.New(), tenant, c.Type.CategoryID, strings.TrimSpace(c.Type.Name), nilIfEmpty(c.Type.Description), c.Type.DefaultRentalPriceDay, c.Type.DefaultRentalPriceWeek, c.Type.DefaultReplacementValue, specifications))
		if err != nil {
			return receipt, err
		}
		items := []*domain.Equipment{}
		if c.InitialItems != nil {
			items, err = createTypeItems(ctx, tx, tenant, et, *c.InitialItems)
			if err != nil {
				return receipt, err
			}
		}
		et.ItemCount = int64(len(items))
		et.StatusSummary = map[string]int64{}
		if len(items) > 0 {
			et.StatusSummary[domain.StatusAvailable] = int64(len(items))
		}
		receipt = domain.TypeItemsReceipt{OperationID: c.OperationID, Action: "create_type", ActorID: actor, AcceptedAt: time.Now().UTC(), EquipmentType: et, Items: items}
		if err := typeAudit(ctx, tx, tenant, actor, et.ID, "inventory.type_created", receipt); err != nil {
			return receipt, err
		}
		for _, item := range items {
			if err := itemCreationAudit(ctx, tx, tenant, actor, c.OperationID, et.ID, item); err != nil {
				return receipt, err
			}
		}
		return receipt, nil
	})
}

func (r *RentalRepo) AddTypeItemsCommand(ctx context.Context, tenant, actor, typeID uuid.UUID, c domain.AddTypeItemsCommand) (domain.AddTypeItemsReceipt, error) {
	var empty domain.AddTypeItemsReceipt
	if typeID == uuid.Nil {
		return empty, badCommand("equipment_type_id erforderlich")
	}
	if err := validateItemBatch(c.Items); err != nil {
		return empty, err
	}
	expected, err := expectedTime(c.ExpectedUpdatedAt)
	if err != nil {
		return empty, err
	}
	return executeMasterdata(ctx, r, tenant, actor, c.OperationID, typeID, "add_type_items", c, func(tx pgx.Tx) (domain.AddTypeItemsReceipt, error) {
		var receipt domain.AddTypeItemsReceipt
		et, err := lockedType(ctx, tx, tenant, typeID)
		if err != nil {
			return receipt, err
		}
		if !et.IsActive {
			return receipt, conflict("Gerätetyp ist nicht aktiv")
		}
		if !et.UpdatedAt.Equal(expected) {
			return receipt, conflict("Gerätetyp wurde geändert. Aktuellen Stand laden.")
		}
		if err := checkCategory(ctx, tx, tenant, et.CategoryID); err != nil {
			return receipt, err
		}
		items, err := createTypeItems(ctx, tx, tenant, et, c.Items)
		if err != nil {
			return receipt, err
		}
		if _, err := tx.Exec(ctx, `UPDATE equipment_types SET updated_at=NOW() WHERE tenant_id=$1 AND id=$2`, tenant, typeID); err != nil {
			return receipt, err
		}
		et, err = lockedType(ctx, tx, tenant, typeID)
		if err != nil {
			return receipt, err
		}
		receipt = domain.AddTypeItemsReceipt{OperationID: c.OperationID, Action: "add_type_items", ActorID: actor, AcceptedAt: time.Now().UTC(), EquipmentTypeID: typeID, UpdatedAt: et.UpdatedAt, Items: items}
		if err := typeAudit(ctx, tx, tenant, actor, typeID, "inventory.items_added", receipt); err != nil {
			return receipt, err
		}
		for _, item := range items {
			if err := itemCreationAudit(ctx, tx, tenant, actor, c.OperationID, typeID, item); err != nil {
				return receipt, err
			}
		}
		return receipt, nil
	})
}

func itemCreationAudit(ctx context.Context, tx pgx.Tx, tenant, actor, operation, typeID uuid.UUID, item *domain.Equipment) error {
	return equipmentAudit(ctx, tx, tenant, actor, item.ID, "inventory.created", struct {
		OperationID     uuid.UUID         `json:"operation_id"`
		ActorID         uuid.UUID         `json:"actor_id"`
		EquipmentTypeID uuid.UUID         `json:"equipment_type_id"`
		Equipment       *domain.Equipment `json:"equipment"`
	}{operation, actor, typeID, item})
}

func createTypeItems(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, et *domain.EquipmentType, batch domain.ItemBatch) ([]*domain.Equipment, error) {
	var specs typeSpecifications
	if len(et.Specifications) != 0 {
		if err := json.Unmarshal(et.Specifications, &specs); err != nil {
			return nil, conflict("Gespeicherte Typ-Spezifikationen sind ungültig")
		}
	}
	start := 1
	if batch.StartNumber != nil {
		start = *batch.StartNumber
	} else {
		var existing int
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM equipment WHERE tenant_id=$1 AND equipment_type_id=$2`, tenant, et.ID).Scan(&existing); err != nil {
			return nil, err
		}
		start = existing + 1
	}
	prefix := strings.TrimSpace(batch.NamePrefix)
	if prefix == "" {
		prefix = et.Name
	}
	items := make([]*domain.Equipment, 0, batch.Count)
	for index := 0; index < batch.Count; index++ {
		number := start + index
		name := fmt.Sprintf("%s %d", prefix, number)
		if !validText(name, 255, true) {
			return nil, badCommand("Generierter Gerätename ist zu lang")
		}
		var duplicate bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM equipment WHERE tenant_id=$1 AND equipment_type_id=$2 AND name=$3)`, tenant, et.ID, name).Scan(&duplicate); err != nil {
			return nil, err
		}
		if duplicate {
			return nil, conflict("Gerätenummer oder Name ist für diesen Typ bereits vorhanden")
		}
		barcode, err := allocateBarcode(ctx, tx, tenant)
		if err != nil {
			return nil, err
		}
		custom := map[string]json.RawMessage{}
		if len(specs.CustomFields) > 0 {
			if err := json.Unmarshal(specs.CustomFields, &custom); err != nil {
				return nil, conflict("Gespeicherte custom_fields sind ungültig")
			}
			if custom == nil {
				custom = map[string]json.RawMessage{}
			}
		}
		if len(specs.Tags) > 0 {
			raw, _ := json.Marshal(specs.Tags)
			custom["tags"] = raw
		}
		customRaw, err := json.Marshal(custom)
		if err != nil {
			return nil, err
		}
		sku := ""
		if specs.SKUPrefix != "" {
			sku = fmt.Sprintf("%s-%d", specs.SKUPrefix, number)
		}
		if !validText(sku, 100, false) {
			return nil, badCommand("Generierte SKU ist zu lang")
		}
		e := &domain.Equipment{ID: uuid.New(), TenantID: tenant, CategoryID: et.CategoryID, EquipmentTypeID: &et.ID,
			Name: name, Description: et.Description, SKU: sku, Barcode: barcode,
			Status: domain.StatusAvailable, Condition: domain.ConditionOperational,
			QuantityTotal: 1, QuantityAvailable: 1, RentalPriceDay: et.DefaultRentalPriceDay,
			RentalPriceWeek: et.DefaultRentalPriceWeek, ReplacementValue: et.DefaultReplacementValue,
			Manufacturer: specs.Manufacturer, Model: specs.Model, WeightGrams: specs.WeightGrams,
			WidthMM: specs.WidthMM, HeightMM: specs.HeightMM, DepthMM: specs.DepthMM,
			CustomFields: customRaw, IsActive: true}
		if err := (&EquipmentRepo{pool: tx}).Create(ctx, e); err != nil {
			return nil, err
		}
		items = append(items, e)
	}
	return items, nil
}
