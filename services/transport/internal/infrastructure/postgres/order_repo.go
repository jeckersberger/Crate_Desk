package postgres

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/transport/internal/domain"
)

// orderSelect reads orders including the totals of their load and costs.
const orderSelect = `
	SELECT o.id, o.tenant_id, o.project_id, o.vehicle_id, o.driver_id, o.driver_user_id, COALESCE(o.type, ''), COALESCE(o.status, ''),
		COALESCE(o.pickup_address, ''), COALESCE(o.delivery_address, ''), o.scheduled_at, o.arrival_at,
		o.km_start, o.km_end, o.completed_at, COALESCE(o.notes, ''), o.created_by, o.created_at, o.updated_at,
		o.distance_km::float8, o.round_trip, o.route_minutes, o.km_rate_cents, o.billable,
		load.items, load.weight, load.volume,
		(SELECT COALESCE(SUM(c.amount_cents), 0)::bigint FROM transport_costs c
			WHERE c.order_id = o.id AND c.tenant_id = o.tenant_id),
		EXISTS (SELECT 1 FROM delivery_proofs p
			WHERE p.transport_order_id = o.id AND p.tenant_id = o.tenant_id AND p.signature_png IS NOT NULL)
	FROM transport_orders o
	CROSS JOIN LATERAL (
		SELECT COUNT(*) AS items,
			COALESCE(SUM(i.weight_kg * i.quantity), 0) AS weight,
			COALESCE(SUM(i.volume_m3 * i.quantity), 0) AS volume
		FROM transport_items i WHERE i.order_id = o.id AND i.tenant_id = o.tenant_id
	) load`

// OrderRepo implements domain.TransportOrderRepository using PostgreSQL.
type OrderRepo struct {
	pool *pgxpool.Pool
}

// NewOrderRepo creates a new OrderRepo.
func NewOrderRepo(pool *pgxpool.Pool) *OrderRepo {
	return &OrderRepo{pool: pool}
}

func scanOrder(row pgx.Row) (*domain.TransportOrder, error) {
	o := &domain.TransportOrder{}
	err := row.Scan(
		&o.ID, &o.TenantID, &o.ProjectID, &o.VehicleID, &o.DriverID, &o.DriverUserID, &o.Type, &o.Status,
		&o.PickupAddress, &o.DeliveryAddress, &o.ScheduledAt, &o.ArrivalAt,
		&o.KmStart, &o.KmEnd, &o.CompletedAt, &o.Notes, &o.CreatedBy, &o.CreatedAt, &o.UpdatedAt,
		&o.DistanceKm, &o.RoundTrip, &o.RouteMinutes, &o.KmRateCents, &o.Billable,
		&o.ItemCount, &o.LoadedWeightKg, &o.LoadedVolumeM3, &o.TotalCostCents, &o.HasDeliveryProof,
	)
	if err != nil {
		return nil, err
	}
	o.DerivePrice()
	return o, nil
}

// Create inserts a new transport order record.
func (r *OrderRepo) Create(ctx context.Context, o *domain.TransportOrder) error {
	_, err := conn(ctx, r.pool).Exec(ctx, `
		INSERT INTO transport_orders (
			id, tenant_id, project_id, vehicle_id, driver_id, type, status,
			pickup_address, delivery_address, scheduled_at, arrival_at, notes, created_by, driver_user_id,
			distance_km, round_trip, route_minutes, km_rate_cents, billable
		) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)`,
		o.ID, o.TenantID, o.ProjectID, o.VehicleID, o.DriverID, o.Type, o.Status,
		nilIfEmpty(o.PickupAddress), nilIfEmpty(o.DeliveryAddress), o.ScheduledAt, o.ArrivalAt,
		nilIfEmpty(o.Notes), o.CreatedBy, o.DriverUserID,
		o.DistanceKm, o.RoundTrip, o.RouteMinutes, o.KmRateCents, o.Billable)
	if err != nil {
		return fmt.Errorf("order_repo: create: %w", err)
	}
	return nil
}

// List returns a filtered, paginated list of transport orders for a tenant plus total count.
func (r *OrderRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.TransportOrderFilter) ([]*domain.TransportOrder, int64, error) {
	conditions := []string{"o.tenant_id = $1"}
	args := []interface{}{tenantID}
	add := func(condition string, value interface{}) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(condition, len(args)))
	}
	if filter.ProjectID != nil {
		add("o.project_id = $%d", *filter.ProjectID)
	}
	if filter.VehicleID != nil {
		add("o.vehicle_id = $%d", *filter.VehicleID)
	}
	if filter.DriverUserID != nil {
		add("o.driver_user_id = $%d", *filter.DriverUserID)
	}
	if len(filter.Statuses) > 0 {
		add("o.status = ANY($%d)", filter.Statuses)
	}
	where := " WHERE " + strings.Join(conditions, " AND ")

	var total int64
	if err := conn(ctx, r.pool).QueryRow(ctx, `SELECT COUNT(*) FROM transport_orders o`+where, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("order_repo: list count: %w", err)
	}

	direction := "DESC"
	if filter.Ascending {
		direction = "ASC"
	}
	args = append(args, filter.PerPage, (filter.Page-1)*filter.PerPage)
	rows, err := conn(ctx, r.pool).Query(ctx, fmt.Sprintf(
		`%s%s ORDER BY o.scheduled_at %s NULLS LAST, o.id LIMIT $%d OFFSET $%d`,
		orderSelect, where, direction, len(args)-1, len(args)), args...)
	if err != nil {
		return nil, 0, fmt.Errorf("order_repo: list: %w", err)
	}
	items, err := collect(rows, scanOrder)
	if err != nil {
		return nil, 0, fmt.Errorf("order_repo: list: %w", err)
	}
	return items, total, nil
}

// GetByID retrieves a transport order by its primary key within a tenant scope.
func (r *OrderRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.TransportOrder, error) {
	o, err := scanOrder(conn(ctx, r.pool).QueryRow(ctx, orderSelect+` WHERE o.id = $1 AND o.tenant_id = $2`, id, tenantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrOrderNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("order_repo: get_by_id: %w", err)
	}
	return o, nil
}

// Lock takes a row lock until the surrounding transaction ends.
func (r *OrderRepo) Lock(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	var locked uuid.UUID
	err := conn(ctx, r.pool).QueryRow(ctx,
		`SELECT id FROM transport_orders WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, id, tenantID).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrOrderNotFound
	}
	if err != nil {
		return fmt.Errorf("order_repo: lock: %w", err)
	}
	return nil
}

// Update updates an existing transport order record.
func (r *OrderRepo) Update(ctx context.Context, o *domain.TransportOrder) error {
	tag, err := conn(ctx, r.pool).Exec(ctx, `
		UPDATE transport_orders SET
			project_id = $3, vehicle_id = $4, driver_id = $5, type = $6, status = $7,
			pickup_address = $8, delivery_address = $9, scheduled_at = $10, arrival_at = $11,
			km_start = $12, km_end = $13, completed_at = $14, notes = $15, driver_user_id = $16,
			distance_km = $17, round_trip = $18, route_minutes = $19, km_rate_cents = $20, billable = $21, updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2`,
		o.ID, o.TenantID, o.ProjectID, o.VehicleID, o.DriverID, o.Type, o.Status,
		nilIfEmpty(o.PickupAddress), nilIfEmpty(o.DeliveryAddress), o.ScheduledAt, o.ArrivalAt,
		o.KmStart, o.KmEnd, o.CompletedAt, nilIfEmpty(o.Notes), o.DriverUserID,
		o.DistanceKm, o.RoundTrip, o.RouteMinutes, o.KmRateCents, o.Billable)
	if err != nil {
		return fmt.Errorf("order_repo: update: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrOrderNotFound
	}
	return nil
}

// VehicleBooked reports whether another open order overlaps [from, to). Older
// orders without arrival count as a booking of one minute at their departure.
func (r *OrderRepo) VehicleBooked(ctx context.Context, tenantID, vehicleID, exceptOrderID uuid.UUID, from, to time.Time) (bool, error) {
	var booked bool
	err := conn(ctx, r.pool).QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM transport_orders
			WHERE tenant_id = $1 AND vehicle_id = $2 AND id <> $3 AND status = ANY($4)
			AND scheduled_at < $6 AND COALESCE(arrival_at, scheduled_at + INTERVAL '1 minute') > $5)`,
		tenantID, vehicleID, exceptOrderID, domain.OpenStatuses, from, to).Scan(&booked)
	if err != nil {
		return false, fmt.Errorf("order_repo: vehicle_booked: %w", err)
	}
	return booked, nil
}

// CountByVehicle counts the vehicle's orders in the given statuses.
func (r *OrderRepo) CountByVehicle(ctx context.Context, tenantID, vehicleID, exceptOrderID uuid.UUID, statuses []string) (int, error) {
	var count int
	err := conn(ctx, r.pool).QueryRow(ctx, `
		SELECT COUNT(*) FROM transport_orders
		WHERE tenant_id = $1 AND vehicle_id = $2 AND id <> $3 AND status = ANY($4)`,
		tenantID, vehicleID, exceptOrderID, statuses).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("order_repo: count_by_vehicle: %w", err)
	}
	return count, nil
}

// Summary aggregates open orders and the orders completed within [from, to).
func (r *OrderRepo) Summary(ctx context.Context, tenantID uuid.UUID, from, to time.Time) (*domain.OrderSummary, error) {
	s := &domain.OrderSummary{}
	err := conn(ctx, r.pool).QueryRow(ctx, `
		SELECT COUNT(*) FILTER (WHERE status = ANY($2)),
			COUNT(*) FILTER (WHERE done),
			COALESCE(SUM(km_end - km_start) FILTER (WHERE done), 0)::bigint,
			(SELECT COALESCE(SUM(c.amount_cents), 0)::bigint FROM transport_costs c
				JOIN transport_orders p ON p.id = c.order_id AND p.tenant_id = c.tenant_id
				WHERE c.tenant_id = $1 AND p.status = 'completed' AND p.completed_at >= $3 AND p.completed_at < $4)
		FROM (SELECT *, status = 'completed' AND completed_at >= $3 AND completed_at < $4 AS done
			FROM transport_orders WHERE tenant_id = $1) o`,
		tenantID, domain.OpenStatuses, from, to).Scan(&s.OpenOrders, &s.CompletedOrders, &s.KmDriven, &s.CostCents)
	if err != nil {
		return nil, fmt.Errorf("order_repo: summary: %w", err)
	}
	return s, nil
}

// Ensure interface compliance at compile time.
var _ domain.TransportOrderRepository = (*OrderRepo)(nil)
