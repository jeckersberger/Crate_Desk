package postgres

import (
	"context"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
)

// The caller owns the equipment row lock throughout every read and write.
func loadLocationBalances(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, s *rental.StockSnapshot) error {
	rows, err := tx.Query(ctx, `SELECT location_id,quantity_available,quantity_blocked FROM equipment_location_stock WHERE tenant_id=$1 AND equipment_id=$2 AND (quantity_available>0 OR quantity_blocked>0) ORDER BY location_id`, tenant, s.EquipmentID)
	if err != nil {
		return err
	}
	defer rows.Close()
	s.Locations = []rental.LocationStock{}
	s.UnassignedAvailable, s.UnassignedBlocked = s.QuantityAvailable, s.QuantityBlocked
	for rows.Next() {
		var b rental.LocationStock
		if err := rows.Scan(&b.LocationID, &b.QuantityAvailable, &b.QuantityBlocked); err != nil {
			return err
		}
		s.Locations = append(s.Locations, b)
		s.UnassignedAvailable -= b.QuantityAvailable
		s.UnassignedBlocked -= b.QuantityBlocked
	}
	return rows.Err()
}

func locationQuantity(s rental.StockSnapshot, location *uuid.UUID, class string) int64 {
	if location == nil {
		if class == "blocked" {
			return s.UnassignedBlocked
		}
		return s.UnassignedAvailable
	}
	for _, b := range s.Locations {
		if b.LocationID == *location {
			if class == "blocked" {
				return b.QuantityBlocked
			}
			return b.QuantityAvailable
		}
	}
	return 0
}

func changeLocationBalance(ctx context.Context, tx pgx.Tx, tenant, equipment uuid.UUID, location *uuid.UUID, class string, delta int) error {
	if location == nil {
		return nil
	} // residual follows the global counters automatically
	available, blocked := 0, 0
	if class == "blocked" {
		blocked = delta
	} else {
		available = delta
	}
	// PostgreSQL checks a negative INSERT tuple before ON CONFLICT, so a debit
	// must use a separate UPDATE after ensuring the row exists.
	if _, err := tx.Exec(ctx, `INSERT INTO equipment_location_stock(tenant_id,equipment_id,location_id) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, tenant, equipment, *location); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE equipment_location_stock SET quantity_available=quantity_available+$4,quantity_blocked=quantity_blocked+$5 WHERE tenant_id=$1 AND equipment_id=$2 AND location_id=$3`, tenant, equipment, *location, available, blocked)
	return err
}

func verifyLocation(ctx context.Context, verify RentalVerifier, location *uuid.UUID, source bool) error {
	if location == nil {
		return nil
	}
	if verify == nil {
		return conflict("Der Lagerplatz konnte nicht geprüft werden. Bitte später erneut versuchen.")
	}
	kind := "location"
	if source {
		kind = "location_source"
	}
	return verify(ctx, kind, *location)
}

func selectCheckoutSource(s rental.StockSnapshot, c *rental.Command) error {
	if c.LocationID == nil && !c.SourceUnassigned {
		count := 0
		if s.UnassignedAvailable > 0 {
			count++
		}
		for _, b := range s.Locations {
			if b.QuantityAvailable > 0 {
				count++
				id := b.LocationID
				c.LocationID = &id
			}
		}
		if count != 1 {
			return conflict("Bitte einen Lagerplatz für die Ausgabe auswählen.")
		}
	}
	if locationQuantity(s, c.LocationID, "available") < int64(c.Quantity) {
		return conflict("Am gewählten Lagerplatz ist nicht genug verfügbar.")
	}
	return nil
}
