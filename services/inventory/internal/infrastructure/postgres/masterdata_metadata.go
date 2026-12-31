package postgres

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"
)

func (r *RentalRepo) UpdateEquipmentMetadataCommand(ctx context.Context, tenant, actor, id uuid.UUID, c domain.MetadataCommand) (domain.EquipmentMetadataReceipt, error) {
	var empty domain.EquipmentMetadataReceipt
	if id == uuid.Nil {
		return empty, badCommand("equipment_id erforderlich")
	}
	expected, err := expectedTime(c.ExpectedUpdatedAt)
	if err != nil {
		return empty, err
	}
	return executeMasterdata(ctx, r, tenant, actor, c.OperationID, id, "update_equipment_metadata", c, func(tx pgx.Tx) (domain.EquipmentMetadataReceipt, error) {
		var receipt domain.EquipmentMetadataReceipt
		current, err := lockedEquipment(ctx, tx, tenant, id)
		if err == nil && current.Loan != nil {
			err = loanedMasterdata(current.Loan.Partner)
		}
		if err != nil {
			return receipt, err
		}
		if !current.UpdatedAt.Equal(expected) {
			return receipt, conflict("Gerät wurde geändert. Aktuellen Stand laden.")
		}
		before := *current
		if err := applyEquipmentChanges(current, c.Changes); err != nil {
			return receipt, err
		}
		if err := checkCategory(ctx, tx, tenant, current.CategoryID); err != nil {
			return receipt, err
		}
		if err := checkType(ctx, tx, tenant, current.EquipmentTypeID); err != nil {
			return receipt, err
		}
		if current.Kind != before.Kind {
			if err := kindChangeAllowed(ctx, tx, tenant, id); err != nil {
				return receipt, err
			}
		}
		if _, changed := c.Changes["barcode"]; changed && current.Barcode == "" {
			if before.Barcode != "" {
				return receipt, conflict("Barcode kann nicht gelöscht werden; bitte Ersatzcode angeben")
			}
			current.Barcode, err = allocateBarcode(ctx, tx, tenant)
			if err != nil {
				return receipt, err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE equipment SET
			category_id=$3,equipment_type_id=$4,name=$5,description=$6,sku=$7,barcode=$8,serial_number=$9,
			rental_price_day=$10,rental_price_week=$11,replacement_value=$12,purchase_price=$13,
			weight_grams=$14,width_mm=$15,height_mm=$16,depth_mm=$17,purchase_date=$18,
			manufacturer=$19,model=$20,image_url=$21,custom_fields=$22,notes=$23,kind=$24,unit=$25,minimum_stock=$26,shop_visible=$27,shop_description=$28,updated_at=NOW()
			WHERE tenant_id=$1 AND id=$2`, tenant, id, current.CategoryID, current.EquipmentTypeID,
			current.Name, nilIfEmpty(current.Description), nilIfEmpty(current.SKU), nilIfEmpty(current.Barcode), nilIfEmpty(current.SerialNumber),
			current.RentalPriceDay, current.RentalPriceWeek, current.ReplacementValue, current.PurchasePrice,
			current.WeightGrams, current.WidthMM, current.HeightMM, current.DepthMM, current.PurchaseDate,
			nilIfEmpty(current.Manufacturer), nilIfEmpty(current.Model), nilIfEmpty(current.ImageURL), nilIfEmptyJSON(current.CustomFields), nilIfEmpty(current.Notes), current.Kind, current.Unit, current.MinimumStock, current.ShopVisible, current.ShopDescription)
		if err != nil {
			return receipt, err
		}
		after, err := lockedEquipment(ctx, tx, tenant, id)
		if err != nil {
			return receipt, err
		}
		receipt = domain.EquipmentMetadataReceipt{OperationID: c.OperationID, Action: "update_equipment_metadata", ActorID: actor, AcceptedAt: time.Now().UTC(), Before: &before, After: after}
		if err := equipmentAudit(ctx, tx, tenant, actor, id, "inventory.metadata", receipt); err != nil {
			return receipt, err
		}
		return receipt, nil
	})
}

func (r *RentalRepo) UpdateTypeMetadataCommand(ctx context.Context, tenant, actor, id uuid.UUID, c domain.MetadataCommand) (domain.TypeMetadataReceipt, error) {
	var empty domain.TypeMetadataReceipt
	if id == uuid.Nil {
		return empty, badCommand("equipment_type_id erforderlich")
	}
	expected, err := expectedTime(c.ExpectedUpdatedAt)
	if err != nil {
		return empty, err
	}
	return executeMasterdata(ctx, r, tenant, actor, c.OperationID, id, "update_type_metadata", c, func(tx pgx.Tx) (domain.TypeMetadataReceipt, error) {
		var receipt domain.TypeMetadataReceipt
		current, err := lockedType(ctx, tx, tenant, id)
		if err != nil {
			return receipt, err
		}
		if !current.UpdatedAt.Equal(expected) {
			return receipt, conflict("Gerätetyp wurde geändert. Aktuellen Stand laden.")
		}
		before := *current
		if err := applyTypeChanges(current, c.Changes); err != nil {
			return receipt, err
		}
		if err := checkCategory(ctx, tx, tenant, current.CategoryID); err != nil {
			return receipt, err
		}
		_, err = tx.Exec(ctx, `UPDATE equipment_types SET category_id=$3,name=$4,description=$5,
			default_rental_price_day=$6,default_rental_price_week=$7,default_replacement_value=$8,
			specifications=$9,updated_at=NOW() WHERE tenant_id=$1 AND id=$2`, tenant, id, current.CategoryID,
			current.Name, nilIfEmpty(current.Description), current.DefaultRentalPriceDay, current.DefaultRentalPriceWeek,
			current.DefaultReplacementValue, nilIfEmptyJSON(current.Specifications))
		if err != nil {
			return receipt, err
		}
		after, err := lockedType(ctx, tx, tenant, id)
		if err != nil {
			return receipt, err
		}
		receipt = domain.TypeMetadataReceipt{OperationID: c.OperationID, Action: "update_type_metadata", ActorID: actor, AcceptedAt: time.Now().UTC(), Before: &before, After: after}
		if err := typeAudit(ctx, tx, tenant, actor, id, "inventory.type_metadata", receipt); err != nil {
			return receipt, err
		}
		return receipt, nil
	})
}
