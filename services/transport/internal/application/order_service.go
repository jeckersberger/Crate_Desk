package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

// OrderInput holds the planning data of a tour. An update replaces all of it, so
// omitted optional fields are cleared. The status changes only via ChangeStatus.
type OrderInput struct {
	ProjectID       *uuid.UUID `json:"project_id,omitempty"`
	VehicleID       *uuid.UUID `json:"vehicle_id,omitempty"`
	DriverID        *uuid.UUID `json:"driver_id,omitempty"`
	Type            string     `json:"type,omitempty"`
	PickupAddress   string     `json:"pickup_address,omitempty"`
	DeliveryAddress string     `json:"delivery_address,omitempty"`
	ScheduledAt     *time.Time `json:"scheduled_at"`
	ArrivalAt       *time.Time `json:"arrival_at"`
	Notes           string     `json:"notes,omitempty"`
	PricingInput
}

// PricingInput holds distance and price for the customer. It may still change
// after the departure, when the final distance is known.
type PricingInput struct {
	DistanceKm   *float64 `json:"distance_km,omitempty"`
	RoundTrip    *bool    `json:"round_trip,omitempty"`
	RouteMinutes *int     `json:"route_minutes,omitempty"`
	KmRateCents  *int     `json:"km_rate_cents,omitempty"`
	Billable     *bool    `json:"billable,omitempty"`
}

// pricing uses the usual case for omitted choices: there and back, billed.
func (in PricingInput) pricing() domain.Pricing {
	return domain.Pricing{
		DistanceKm: in.DistanceKm, RoundTrip: in.RoundTrip == nil || *in.RoundTrip, RouteMinutes: in.RouteMinutes,
		KmRateCents: in.KmRateCents, Billable: in.Billable == nil || *in.Billable,
	}
}

func (in OrderInput) apply(o *domain.TransportOrder) error {
	o.ProjectID, o.VehicleID, o.DriverID = in.ProjectID, in.VehicleID, in.DriverID
	if in.Type != "" {
		o.Type = in.Type
	}
	o.PickupAddress = strings.TrimSpace(in.PickupAddress)
	o.DeliveryAddress = strings.TrimSpace(in.DeliveryAddress)
	o.ScheduledAt, o.ArrivalAt = in.ScheduledAt, in.ArrivalAt
	o.Notes = strings.TrimSpace(in.Notes)
	o.Pricing = in.pricing()
	return o.Validate()
}

// StatusInput requests a status change with optional odometer readings.
type StatusInput struct {
	Status  string `json:"status"`
	KmStart *int   `json:"km_start,omitempty"`
	KmEnd   *int   `json:"km_end,omitempty"`
	Note    string `json:"note,omitempty"`
}

// MileageInput corrects the odometer readings of a tour.
type MileageInput struct {
	KmStart *int `json:"km_start,omitempty"`
	KmEnd   *int `json:"km_end,omitempty"`
}

// OrderRepositories bundles the persistence ports used by OrderService.
type OrderRepositories struct {
	Orders   domain.TransportOrderRepository
	Items    domain.TransportItemRepository
	Costs    domain.TransportCostRepository
	Events   domain.OrderEventRepository
	Proofs   domain.DeliveryProofRepository
	Vehicles domain.VehicleRepository
	Drivers  domain.DriverDirectory
	Tx       domain.TxManager
}

// OrderService implements the application-level use cases for tours.
type OrderService struct {
	OrderRepositories
	logger zerolog.Logger
}

// NewOrderService constructs a new OrderService.
func NewOrderService(repos OrderRepositories, logger zerolog.Logger) *OrderService {
	return &OrderService{OrderRepositories: repos, logger: logger.With().Str("service", "order").Logger()}
}

// Create plans a new tour and reserves its vehicle.
func (s *OrderService) Create(ctx context.Context, tenantID uuid.UUID, actor domain.Actor, authorization string, in OrderInput) (*domain.TransportOrder, error) {
	order := &domain.TransportOrder{
		ID: uuid.New(), TenantID: tenantID, Type: domain.OrderTypeDelivery,
		Status: domain.StatusPlanned, CreatedBy: &actor.ID,
	}
	if err := in.apply(order); err != nil {
		return nil, err
	}
	var err error
	if order.DriverUserID, err = s.driverAccount(ctx, authorization, tenantID, in.DriverID); err != nil {
		return nil, err
	}
	err = s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		if err := s.reserveVehicle(ctx, order); err != nil {
			return err
		}
		if err := s.Orders.Create(ctx, order); err != nil {
			return err
		}
		return s.log(ctx, order, actor, domain.OrderEvent{Kind: domain.EventCreated, ToStatus: order.Status})
	})
	if err != nil {
		return nil, fmt.Errorf("create order: %w", err)
	}
	s.logger.Info().Str("order_id", order.ID.String()).Str("tenant_id", tenantID.String()).Msg("transport order created")
	return s.GetByID(ctx, order.ID, tenantID)
}

// driverAccount asks the crew service for the driver's account. It runs before
// the transaction, so a slow answer never holds a lock.
func (s *OrderService) driverAccount(ctx context.Context, authorization string, tenantID uuid.UUID, driverID *uuid.UUID) (*uuid.UUID, error) {
	if driverID == nil {
		return nil, nil
	}
	return s.Drivers.Account(ctx, authorization, tenantID, *driverID)
}

// reserveVehicle locks the vehicle and rejects overlapping bookings. It must run
// in the transaction that stores the order.
func (s *OrderService) reserveVehicle(ctx context.Context, order *domain.TransportOrder) error {
	if order.VehicleID == nil {
		return nil
	}
	vehicle, err := s.lockedVehicle(ctx, order)
	if err != nil {
		return err
	}
	if !vehicle.IsActive {
		return domain.ErrVehicleRetired
	}
	booked, err := s.Orders.VehicleBooked(ctx, order.TenantID, vehicle.ID, order.ID, *order.ScheduledAt, *order.ArrivalAt)
	if err != nil {
		return err
	}
	if booked {
		return domain.ErrVehicleBooked
	}
	if order.Status == domain.StatusLoading {
		return s.occupyVehicle(ctx, order, vehicle)
	}
	return nil
}

func (s *OrderService) lockedVehicle(ctx context.Context, order *domain.TransportOrder) (*domain.Vehicle, error) {
	if err := s.Vehicles.Lock(ctx, *order.VehicleID, order.TenantID); err != nil {
		return nil, err
	}
	return s.Vehicles.GetByID(ctx, *order.VehicleID, order.TenantID)
}

// occupyVehicle verifies that the locked vehicle can physically be loaded now.
func (s *OrderService) occupyVehicle(ctx context.Context, order *domain.TransportOrder, vehicle *domain.Vehicle) error {
	if !vehicle.IsActive {
		return domain.ErrVehicleRetired
	}
	if vehicle.InMaintenance {
		return domain.ErrVehicleInMaintenance
	}
	running, err := s.Orders.CountByVehicle(ctx, order.TenantID, vehicle.ID, order.ID, domain.RunningStatuses)
	if err != nil {
		return err
	}
	if running > 0 {
		return domain.ErrVehicleInUse
	}
	return nil
}

// List returns a filtered, paginated list of tours.
func (s *OrderService) List(ctx context.Context, tenantID uuid.UUID, filter domain.TransportOrderFilter) ([]*domain.TransportOrder, int64, error) {
	filter.Page, filter.PerPage = max(filter.Page, 1), max(filter.PerPage, 1)
	for _, status := range filter.Statuses {
		if !domain.ValidStatus(status) {
			return nil, 0, domain.ErrInvalidStatus
		}
	}
	items, total, err := s.Orders.List(ctx, tenantID, filter)
	if err != nil {
		return nil, 0, fmt.Errorf("list orders: %w", err)
	}
	return items, total, nil
}

// Summary aggregates open tours and the tours completed in [from, to).
func (s *OrderService) Summary(ctx context.Context, tenantID uuid.UUID, from, to time.Time) (*domain.OrderSummary, error) {
	if !to.After(from) {
		return nil, domain.ErrInvalidPeriod
	}
	return s.Orders.Summary(ctx, tenantID, from, to)
}

// GetByID returns a tour by its ID within a tenant scope.
func (s *OrderService) GetByID(ctx context.Context, id, tenantID uuid.UUID) (*domain.TransportOrder, error) {
	order, err := s.Orders.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, fmt.Errorf("get order: %w", err)
	}
	return order, nil
}

// Update replaces the planning data of a tour that has not departed yet. Saving
// also refreshes the driver's account.
func (s *OrderService) Update(ctx context.Context, id, tenantID uuid.UUID, authorization string, in OrderInput) (*domain.TransportOrder, error) {
	account, err := s.driverAccount(ctx, authorization, tenantID, in.DriverID)
	if err != nil {
		return nil, err
	}
	return s.change(ctx, id, tenantID, func(ctx context.Context, order *domain.TransportOrder) error {
		if err := order.Editable(); err != nil {
			return err
		}
		if err := in.apply(order); err != nil {
			return err
		}
		order.DriverUserID = account
		if order.Status == domain.StatusLoading && order.VehicleID == nil {
			return domain.ErrNoVehicleAssigned
		}
		return s.reserveVehicle(ctx, order)
	})
}

// ChangeStatus moves a tour through the workflow and records odometer readings.
func (s *OrderService) ChangeStatus(ctx context.Context, id, tenantID uuid.UUID, actor domain.Actor, in StatusInput) (*domain.TransportOrder, error) {
	note := strings.TrimSpace(in.Note)
	if len([]rune(note)) > 2000 {
		return nil, domain.ErrInvalidNote
	}
	return s.change(ctx, id, tenantID, func(ctx context.Context, order *domain.TransportOrder) error {
		if err := order.AuthorizeStatus(actor, in.Status); err != nil {
			return err
		}
		previous := order.Status
		if err := order.Transition(in.Status, time.Now()); err != nil {
			return err
		}
		if err := order.SetMileage(in.KmStart, in.KmEnd); err != nil {
			return err
		}
		if err := s.checkDeparture(ctx, order); err != nil {
			return err
		}
		return s.log(ctx, order, actor, domain.OrderEvent{
			Kind: domain.EventStatus, FromStatus: previous, ToStatus: order.Status, Note: note,
		})
	})
}

// checkDeparture guards the two steps that involve the physical vehicle.
func (s *OrderService) checkDeparture(ctx context.Context, order *domain.TransportOrder) error {
	if order.Status != domain.StatusLoading && order.Status != domain.StatusInTransit {
		return nil
	}
	vehicle, err := s.lockedVehicle(ctx, order)
	if err != nil {
		return err
	}
	if err := s.occupyVehicle(ctx, order, vehicle); err != nil {
		return err
	}
	if order.Status == domain.StatusLoading {
		return nil
	}
	items, err := s.Items.ListByOrder(ctx, order.ID, order.TenantID)
	if err != nil {
		return err
	}
	if !domain.CheckCapacity(vehicle, items).FitsWeight {
		return domain.ErrOverweight
	}
	return nil
}

// CorrectMileage changes the odometer readings of a departed tour.
func (s *OrderService) CorrectMileage(ctx context.Context, id, tenantID uuid.UUID, actor domain.Actor, in MileageInput) (*domain.TransportOrder, error) {
	if in.KmStart == nil && in.KmEnd == nil {
		return nil, domain.ErrInvalidMileage
	}
	return s.change(ctx, id, tenantID, func(ctx context.Context, order *domain.TransportOrder) error {
		if err := order.AuthorizeWork(actor); err != nil {
			return err
		}
		before := mileage(order)
		if err := order.SetMileage(in.KmStart, in.KmEnd); err != nil {
			return err
		}
		return s.log(ctx, order, actor, domain.OrderEvent{Kind: domain.EventMileage, Note: before + " → " + mileage(order)})
	})
}

// SetPricing changes distance and price in every state except cancelled.
func (s *OrderService) SetPricing(ctx context.Context, id, tenantID uuid.UUID, in PricingInput) (*domain.TransportOrder, error) {
	return s.change(ctx, id, tenantID, func(_ context.Context, order *domain.TransportOrder) error {
		if order.Status == domain.StatusCancelled {
			return domain.ErrPriceCancelled
		}
		order.Pricing = in.pricing()
		return order.Normalize()
	})
}

func mileage(order *domain.TransportOrder) string {
	format := func(value *int) string {
		if value == nil {
			return "offen"
		}
		return fmt.Sprintf("%d km", *value)
	}
	return format(order.KmStart) + " bis " + format(order.KmEnd)
}

// change loads the locked order, applies fn and stores the result atomically.
func (s *OrderService) change(ctx context.Context, id, tenantID uuid.UUID, fn func(context.Context, *domain.TransportOrder) error) (*domain.TransportOrder, error) {
	err := s.Tx.WithinTx(ctx, func(ctx context.Context) error {
		order, err := s.lockedOrder(ctx, id, tenantID)
		if err != nil {
			return err
		}
		if err := fn(ctx, order); err != nil {
			return err
		}
		return s.Orders.Update(ctx, order)
	})
	if err != nil {
		return nil, fmt.Errorf("update order: %w", err)
	}
	s.logger.Info().Str("order_id", id.String()).Str("tenant_id", tenantID.String()).Msg("transport order updated")
	return s.GetByID(ctx, id, tenantID)
}

func (s *OrderService) lockedOrder(ctx context.Context, id, tenantID uuid.UUID) (*domain.TransportOrder, error) {
	if err := s.Orders.Lock(ctx, id, tenantID); err != nil {
		return nil, err
	}
	return s.Orders.GetByID(ctx, id, tenantID)
}

func (s *OrderService) log(ctx context.Context, order *domain.TransportOrder, actor domain.Actor, event domain.OrderEvent) error {
	event.ID, event.TenantID, event.OrderID = uuid.New(), order.TenantID, order.ID
	event.ActorID, event.ActorEmail = actor.ID, actor.Email
	return s.Events.Create(ctx, &event)
}
