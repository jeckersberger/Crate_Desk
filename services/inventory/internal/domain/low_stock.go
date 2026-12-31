package domain

import (
	"context"

	"github.com/google/uuid"
)

// LowStockAlert is one shortage that nobody has been told about yet.
type LowStockAlert struct {
	ID            uuid.UUID
	TenantID      uuid.UUID
	EquipmentID   uuid.UUID
	WarehouseID   *uuid.UUID
	Name          string
	Unit          string
	WarehouseName string
	Quantity      int
	MinimumStock  int
}

// LowStockOutbox remembers shortages until they were announced.
type LowStockOutbox interface {
	// Refresh opens a shortage for every minimum that is newly undershot and
	// closes those that have recovered.
	Refresh(ctx context.Context) error
	// Claim returns all waiting shortages of one company; none when nothing waits.
	Claim(ctx context.Context) ([]LowStockAlert, error)
	MarkNotified(ctx context.Context, ids []uuid.UUID) error
}
