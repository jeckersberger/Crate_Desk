package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// TransportOrderFilter holds optional criteria for listing transport orders.
type TransportOrderFilter struct {
	ProjectID *uuid.UUID
	VehicleID *uuid.UUID
	// DriverUserID lists only the tours of this user account.
	DriverUserID *uuid.UUID
	Statuses     []string
	// Ascending lists the next departure first instead of the latest one.
	Ascending bool
	Page      int
	PerPage   int
}

// TxManager runs fn atomically. Repositories called with the context passed to
// fn take part in the transaction.
type TxManager interface {
	WithinTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// VehicleRepository defines persistence operations for Vehicle aggregates.
type VehicleRepository interface {
	Create(ctx context.Context, vehicle *Vehicle) error
	List(ctx context.Context, tenantID uuid.UUID) ([]*Vehicle, error)
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*Vehicle, error)
	// Lock blocks concurrent bookings of the vehicle until the transaction ends.
	Lock(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
	Update(ctx context.Context, vehicle *Vehicle) error
	Delete(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
}

// TransportOrderRepository defines persistence operations for TransportOrder aggregates.
type TransportOrderRepository interface {
	Create(ctx context.Context, order *TransportOrder) error
	List(ctx context.Context, tenantID uuid.UUID, filter TransportOrderFilter) ([]*TransportOrder, int64, error)
	GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*TransportOrder, error)
	// Lock blocks concurrent changes of the order until the transaction ends.
	Lock(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error
	Update(ctx context.Context, order *TransportOrder) error
	// VehicleBooked reports whether another open order overlaps [from, to).
	VehicleBooked(ctx context.Context, tenantID, vehicleID, exceptOrderID uuid.UUID, from, to time.Time) (bool, error)
	// CountByVehicle counts the vehicle's orders in the given statuses.
	CountByVehicle(ctx context.Context, tenantID, vehicleID, exceptOrderID uuid.UUID, statuses []string) (int, error)
	Summary(ctx context.Context, tenantID uuid.UUID, from, to time.Time) (*OrderSummary, error)
}

// TransportItemRepository defines persistence operations for TransportItem aggregates.
type TransportItemRepository interface {
	Create(ctx context.Context, item *TransportItem) error
	Update(ctx context.Context, item *TransportItem) error
	Delete(ctx context.Context, id, orderID, tenantID uuid.UUID) error
	ListByOrder(ctx context.Context, orderID, tenantID uuid.UUID) ([]*TransportItem, error)
	// LoadedElsewhere sums the quantities per equipment on all other tours of the
	// same project and direction that are not cancelled. It blocks concurrent
	// calls for the same project until the transaction ends.
	LoadedElsewhere(ctx context.Context, order *TransportOrder) (map[uuid.UUID]int, error)
}

// TransportCostRepository defines persistence operations for TransportCost aggregates.
type TransportCostRepository interface {
	Create(ctx context.Context, cost *TransportCost) error
	Delete(ctx context.Context, id, orderID, tenantID uuid.UUID) error
	ListByOrder(ctx context.Context, orderID, tenantID uuid.UUID) ([]*TransportCost, error)
}

// DeliveryProofRepository stores at most one immutable proof per order.
type DeliveryProofRepository interface {
	Create(ctx context.Context, proof *DeliveryProof) error
	GetByOrder(ctx context.Context, orderID, tenantID uuid.UUID) (*DeliveryProof, error)
}

// OrderEventRepository stores the append-only tour log.
type OrderEventRepository interface {
	Create(ctx context.Context, event *OrderEvent) error
	ListByOrder(ctx context.Context, orderID, tenantID uuid.UUID) ([]*OrderEvent, error)
}
