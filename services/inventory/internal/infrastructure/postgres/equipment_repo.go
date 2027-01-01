package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/inventory/internal/domain"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rfid"
)

// equipmentColumns lists all columns of the equipment table for consistent scanning.
const equipmentColumns = `
	id, tenant_id, category_id, equipment_type_id, name, description, sku, barcode, qr_code,
	serial_number, rfid_tag, status, condition, quantity_total, quantity_available, quantity_blocked, quantity_in_transit,
	rental_price_day, rental_price_week, replacement_value,
	weight_grams, width_mm, height_mm, depth_mm,
	location_id, purchase_date, purchase_price, manufacturer, model, image_url,
	custom_fields, notes, is_active, created_at, updated_at, kind, unit, minimum_stock,
	shop_visible, shop_description,
	loan_id, loan_partner, loan_from, loan_until, loan_barcode, loan_rfid, loan_serial`

// notEndedLoan hides devices that went back to a partner company.
const notEndedLoan = `(loan_id IS NULL OR is_active)`

// EquipmentRepo implements domain.EquipmentRepository using PostgreSQL.
type EquipmentRepo struct {
	pool database.DBTX
}

// NewEquipmentRepo creates a new EquipmentRepo.
func NewEquipmentRepo(pool *pgxpool.Pool) *EquipmentRepo {
	return &EquipmentRepo{pool: pool}
}

// scanEquipment scans a single equipment row into a domain.Equipment, handling nullable columns.
func scanEquipment(row pgx.Row) (*domain.Equipment, error) {
	e := &domain.Equipment{}
	var (
		description  *string
		sku          *string
		barcode      *string
		qrCode       *string
		serialNumber *string
		rfidTag      *string
		manufacturer *string
		model        *string
		imageURL     *string
		notes        *string
		customFields []byte
		loan         loanColumns
	)

	err := row.Scan(
		&e.ID, &e.TenantID, &e.CategoryID, &e.EquipmentTypeID,
		&e.Name, &description, &sku, &barcode, &qrCode,
		&serialNumber, &rfidTag, &e.Status, &e.Condition,
		&e.QuantityTotal, &e.QuantityAvailable, &e.QuantityBlocked, &e.QuantityInTransit,
		&e.RentalPriceDay, &e.RentalPriceWeek, &e.ReplacementValue,
		&e.WeightGrams, &e.WidthMM, &e.HeightMM, &e.DepthMM,
		&e.LocationID, &e.PurchaseDate, &e.PurchasePrice,
		&manufacturer, &model, &imageURL,
		&customFields, &notes,
		&e.IsActive, &e.CreatedAt, &e.UpdatedAt,
		&e.Kind, &e.Unit, &e.MinimumStock,
		&e.ShopVisible, &e.ShopDescription,
		&loan.id, &loan.partner, &loan.from, &loan.until, &loan.barcode, &loan.rfid, &loan.serial,
	)
	if err != nil {
		return nil, err
	}

	if description != nil {
		e.Description = *description
	}
	if sku != nil {
		e.SKU = *sku
	}
	if barcode != nil {
		e.Barcode = *barcode
	}
	if qrCode != nil {
		e.QRCode = *qrCode
	}
	if serialNumber != nil {
		e.SerialNumber = *serialNumber
	}
	if rfidTag != nil {
		e.RFIDTag = *rfidTag
	}
	if manufacturer != nil {
		e.Manufacturer = *manufacturer
	}
	if model != nil {
		e.Model = *model
	}
	if imageURL != nil {
		e.ImageURL = *imageURL
	}
	if notes != nil {
		e.Notes = *notes
	}
	if customFields != nil {
		e.CustomFields = json.RawMessage(customFields)
	}
	e.Loan = loan.value()

	return e, nil
}

// Create inserts a new equipment record and scans back the generated fields.
func (r *EquipmentRepo) Create(ctx context.Context, equipment *domain.Equipment) error {
	if strings.TrimSpace(equipment.RFIDTag) != "" {
		return apperrors.Wrap(apperrors.ErrConflict, "RFID EPC nur über /api/v1/equipment/{id}/rfid-commands zuordnen")
	}
	equipment.RFIDTag = ""
	if equipment.Kind == "" {
		equipment.Kind = domain.KindDevice
	}
	if equipment.Unit == "" {
		equipment.Unit = domain.DefaultUnit
	}
	query := `
		INSERT INTO equipment (
			id, tenant_id, category_id, equipment_type_id, name, description, sku, barcode, qr_code,
			serial_number, rfid_tag, status, condition, quantity_total, quantity_available,
			rental_price_day, rental_price_week, replacement_value,
			weight_grams, width_mm, height_mm, depth_mm,
			location_id, purchase_date, purchase_price, manufacturer, model, image_url,
			custom_fields, notes, is_active, kind, unit, minimum_stock,
			shop_visible, shop_description
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, $8, $9,
			$10, $11, $12, $13, $14, $15,
			$16, $17, $18,
			$19, $20, $21, $22,
			$23, $24, $25, $26, $27, $28,
			$29, $30, $31, $32, $33, $34, $35, $36
		) RETURNING id, created_at, updated_at`

	err := r.pool.QueryRow(ctx, query,
		equipment.ID, equipment.TenantID, equipment.CategoryID, equipment.EquipmentTypeID,
		equipment.Name, nilIfEmpty(equipment.Description), nilIfEmpty(equipment.SKU),
		nilIfEmpty(equipment.Barcode), nilIfEmpty(equipment.QRCode),
		nilIfEmpty(equipment.SerialNumber), nilIfEmpty(equipment.RFIDTag),
		equipment.Status, equipment.Condition,
		equipment.QuantityTotal, equipment.QuantityAvailable,
		equipment.RentalPriceDay, equipment.RentalPriceWeek, equipment.ReplacementValue,
		equipment.WeightGrams, equipment.WidthMM, equipment.HeightMM, equipment.DepthMM,
		equipment.LocationID, equipment.PurchaseDate, equipment.PurchasePrice,
		nilIfEmpty(equipment.Manufacturer), nilIfEmpty(equipment.Model), nilIfEmpty(equipment.ImageURL),
		nilIfEmptyJSON(equipment.CustomFields), nilIfEmpty(equipment.Notes),
		equipment.IsActive, equipment.Kind, equipment.Unit, equipment.MinimumStock,
		equipment.ShopVisible, equipment.ShopDescription,
	).Scan(&equipment.ID, &equipment.CreatedAt, &equipment.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if strings.Contains(pgErr.ConstraintName, "barcode") {
				return domain.ErrDuplicateBarcode
			}
			if strings.Contains(pgErr.ConstraintName, "rfid") {
				return domain.ErrDuplicateRFID
			}
		}
		return fmt.Errorf("equipment_repo: create: %w", err)
	}
	return nil
}

// GetByID retrieves a single equipment record by primary key scoped to a tenant.
func (r *EquipmentRepo) GetByID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) (*domain.Equipment, error) {
	query := fmt.Sprintf(`SELECT %s FROM equipment WHERE id = $1 AND tenant_id = $2`, equipmentColumns)
	e, err := scanEquipment(r.pool.QueryRow(ctx, query, id, tenantID))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("equipment_repo: get_by_id: %w", err)
	}
	return r.withHolds(ctx, tenantID, e)
}

// GetByBarcode retrieves equipment by its unique barcode within a tenant.
func (r *EquipmentRepo) GetByBarcode(ctx context.Context, tenantID uuid.UUID, barcode string) (*domain.Equipment, error) {
	query := fmt.Sprintf(`SELECT %s FROM equipment WHERE tenant_id = $1 AND barcode = $2`, equipmentColumns)
	e, err := scanEquipment(r.pool.QueryRow(ctx, query, tenantID, barcode))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("equipment_repo: get_by_barcode: %w", err)
	}
	return r.withHolds(ctx, tenantID, e)
}

// GetByRFID retrieves equipment by its unique RFID tag within a tenant.
func (r *EquipmentRepo) GetByRFID(ctx context.Context, tenantID uuid.UUID, rfidTag string) (*domain.Equipment, error) {
	query := fmt.Sprintf(`SELECT %s FROM equipment WHERE tenant_id = $1 AND upper(btrim(rfid_tag)) = $2`, equipmentColumns)
	e, err := scanEquipment(r.pool.QueryRow(ctx, query, tenantID, rfid.CanonicalTag(rfidTag)))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("equipment_repo: get_by_rfid: %w", err)
	}
	return r.withHolds(ctx, tenantID, e)
}

// ResolveCandidates preserves ambiguity instead of choosing a first row. Codes of
// partner companies may equal own ones; projectID puts devices of that project first
// and leaves the others out.
func (r *EquipmentRepo) ResolveCandidates(ctx context.Context, tenantID uuid.UUID, identifier, kind string, projectID *uuid.UUID) ([]domain.ScanCandidate, error) {
	var condition string
	switch kind {
	case "rfid":
		condition = `(upper(btrim(rfid_tag))=$2 OR (loan_rfid=$2 AND is_active))`
	case "barcode":
		condition = `(barcode=$2 OR (loan_barcode=$2 AND is_active))`
	case "serial":
		condition = `(serial_number=$2 OR (loan_serial=$2 AND is_active))`
	case "":
		condition = `(barcode=$2 OR serial_number=$2 OR upper(btrim(rfid_tag))=upper(btrim($2)) OR ((loan_barcode=$2 OR loan_serial=$2 OR loan_rfid=upper(btrim($2))) AND is_active))`
	default:
		return nil, apperrors.ErrBadRequest
	}
	value := identifier
	if kind == "rfid" {
		value = rfid.CanonicalTag(identifier)
	}
	rows, err := r.pool.Query(ctx, `WITH found AS (
			SELECT id, name, COALESCE(loan_partner,'') AS partner, $3::uuid IS NOT NULL AND EXISTS (SELECT 1 FROM rental_allocations a
				WHERE a.tenant_id=$1 AND a.project_id=$3 AND a.equipment_id=equipment.id AND a.status<>'released' AND a.quantity>a.returned+a.returned_damaged) AS planned
			FROM equipment WHERE tenant_id=$1 AND `+condition+`)
		SELECT id, name, partner FROM found WHERE planned OR NOT EXISTS (SELECT 1 FROM found WHERE planned)
		ORDER BY partner<>'', name, id LIMIT $4`, tenantID, value, projectID, maxScanCandidates)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (c domain.ScanCandidate, err error) {
		var partner string
		err = row.Scan(&c.ID, &c.Name, &partner)
		c.Loan, c.Origin = partner != "", domain.Origin(partner)
		return
	})
}

const maxScanCandidates = 20

// GetBySerialNumber retrieves equipment by its serial number within a tenant.
func (r *EquipmentRepo) GetBySerialNumber(ctx context.Context, tenantID uuid.UUID, serialNumber string) (*domain.Equipment, error) {
	query := fmt.Sprintf(`SELECT %s FROM equipment WHERE tenant_id = $1 AND serial_number = $2`, equipmentColumns)
	e, err := scanEquipment(r.pool.QueryRow(ctx, query, tenantID, serialNumber))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperrors.ErrNotFound
		}
		return nil, fmt.Errorf("equipment_repo: get_by_serial_number: %w", err)
	}
	return e, nil
}

// List returns a filtered, paginated list of equipment for a tenant plus total count.
func (r *EquipmentRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.EquipmentFilter) ([]*domain.Equipment, int64, error) {
	// Build dynamic WHERE clause.
	conditions := []string{"tenant_id = $1", notEndedLoan}
	args := []interface{}{tenantID}
	argIdx := 2

	if filter.IDs != nil {
		conditions = append(conditions, fmt.Sprintf("id = ANY($%d)", argIdx))
		args = append(args, filter.IDs)
		argIdx++
	}
	if filter.CategoryID != nil {
		conditions = append(conditions, fmt.Sprintf("category_id = $%d", argIdx))
		args = append(args, *filter.CategoryID)
		argIdx++
	}
	if filter.TypeID != nil {
		conditions = append(conditions, fmt.Sprintf("equipment_type_id = $%d", argIdx))
		args = append(args, *filter.TypeID)
		argIdx++
	}
	if filter.Status != nil {
		conditions = append(conditions, fmt.Sprintf("status = $%d", argIdx))
		args = append(args, *filter.Status)
		argIdx++
	}
	if filter.Condition != nil {
		conditions = append(conditions, fmt.Sprintf("condition = $%d", argIdx))
		args = append(args, *filter.Condition)
		argIdx++
	}
	if filter.Held != nil {
		conditions = append(conditions, fmt.Sprintf("EXISTS(SELECT 1 FROM equipment_holds h WHERE h.tenant_id = equipment.tenant_id AND h.equipment_id = equipment.id AND h.released_at IS NULL) = $%d", argIdx))
		args = append(args, *filter.Held)
		argIdx++
	}
	if filter.Loan != nil {
		conditions = append(conditions, fmt.Sprintf("(loan_id IS NOT NULL) = $%d", argIdx))
		args = append(args, *filter.Loan)
		argIdx++
	}
	if filter.Search != nil && *filter.Search != "" {
		fields := []string{"name", "description", "barcode", "serial_number", "loan_barcode", "loan_serial", "loan_partner"}
		if filter.SearchSKU {
			fields = append(fields, "sku")
		}
		// Own fields such as a number plate are found by their value.
		conditions = append(conditions, fmt.Sprintf("(%s ILIKE $%d OR EXISTS(SELECT 1 FROM jsonb_each_text(CASE WHEN jsonb_typeof(custom_fields)='object' THEN custom_fields ELSE '{}' END) f WHERE f.value ILIKE $%[2]d))", strings.Join(fields, fmt.Sprintf(" ILIKE $%d OR ", argIdx)), argIdx))
		// The entered text is literal; % and _ are no wildcards for users.
		args = append(args, "%"+strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(*filter.Search)+"%")
		argIdx++
	}

	where := strings.Join(conditions, " AND ")

	// Count query.
	var total int64
	countQuery := fmt.Sprintf(`SELECT COUNT(*) FROM equipment WHERE %s`, where)
	err := r.pool.QueryRow(ctx, countQuery, args...).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("equipment_repo: list count: %w", err)
	}

	// Data query with pagination.
	offset := (filter.Page - 1) * filter.PerPage
	dataQuery := fmt.Sprintf(
		`SELECT %s FROM equipment WHERE %s ORDER BY created_at DESC,id DESC LIMIT $%d OFFSET $%d`,
		equipmentColumns, where, argIdx, argIdx+1,
	)
	args = append(args, filter.PerPage, offset)

	rows, err := r.pool.Query(ctx, dataQuery, args...)
	if err != nil {
		return nil, 0, fmt.Errorf("equipment_repo: list query: %w", err)
	}
	defer rows.Close()

	var items []*domain.Equipment
	for rows.Next() {
		e, scanErr := scanEquipment(rows)
		if scanErr != nil {
			return nil, 0, fmt.Errorf("equipment_repo: list scan: %w", scanErr)
		}
		items = append(items, e)
	}
	if err = rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("equipment_repo: list rows: %w", err)
	}
	return items, total, r.attachHolds(ctx, tenantID, items...)
}

// Update modifies an existing equipment record.
func (r *EquipmentRepo) update(ctx context.Context, equipment *domain.Equipment) error {
	query := `
		UPDATE equipment SET
			category_id = $3, equipment_type_id = $4, name = $5, description = $6,
			sku = $7, barcode = $8, qr_code = $9, serial_number = $10,
			status = $11, condition = $12, quantity_total = $13, quantity_available = $14,
			rental_price_day = $15, rental_price_week = $16, replacement_value = $17,
			weight_grams = $18, width_mm = $19, height_mm = $20, depth_mm = $21,
			location_id = $22, purchase_date = $23, purchase_price = $24,
			manufacturer = $25, model = $26, image_url = $27,
			custom_fields = $28, notes = $29, is_active = $30,
			updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2
		RETURNING updated_at`

	err := r.pool.QueryRow(ctx, query,
		equipment.ID, equipment.TenantID,
		equipment.CategoryID, equipment.EquipmentTypeID,
		equipment.Name, nilIfEmpty(equipment.Description),
		nilIfEmpty(equipment.SKU), nilIfEmpty(equipment.Barcode), nilIfEmpty(equipment.QRCode),
		nilIfEmpty(equipment.SerialNumber),
		equipment.Status, equipment.Condition,
		equipment.QuantityTotal, equipment.QuantityAvailable,
		equipment.RentalPriceDay, equipment.RentalPriceWeek, equipment.ReplacementValue,
		equipment.WeightGrams, equipment.WidthMM, equipment.HeightMM, equipment.DepthMM,
		equipment.LocationID, equipment.PurchaseDate, equipment.PurchasePrice,
		nilIfEmpty(equipment.Manufacturer), nilIfEmpty(equipment.Model), nilIfEmpty(equipment.ImageURL),
		nilIfEmptyJSON(equipment.CustomFields), nilIfEmpty(equipment.Notes),
		equipment.IsActive,
	).Scan(&equipment.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			if strings.Contains(pgErr.ConstraintName, "barcode") {
				return domain.ErrDuplicateBarcode
			}
			if strings.Contains(pgErr.ConstraintName, "rfid") {
				return domain.ErrDuplicateRFID
			}
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return apperrors.ErrNotFound
		}
		return fmt.Errorf("equipment_repo: update: %w", err)
	}
	return nil
}

// UpdateStatus changes the status of an equipment item.
func (r *EquipmentRepo) updateStatus(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, status string) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE equipment SET status = $3, updated_at = NOW() WHERE id = $1 AND tenant_id = $2`,
		id, tenantID, status,
	)
	if err != nil {
		return fmt.Errorf("equipment_repo: update_status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

// UpdateCondition changes the condition of an equipment item.
func (r *EquipmentRepo) updateCondition(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, condition string) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE equipment SET condition = $3, updated_at = NOW() WHERE id = $1 AND tenant_id = $2`,
		id, tenantID, condition,
	)
	if err != nil {
		return fmt.Errorf("equipment_repo: update_condition: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

// AssignRFID rejects the legacy mutation path.
func (r *EquipmentRepo) AssignRFID(ctx context.Context, id uuid.UUID, tenantID uuid.UUID, rfidTag string) error {
	return apperrors.Wrap(apperrors.ErrConflict, "RFID EPC nur über /api/v1/equipment/{id}/rfid-commands zuordnen")
}

// Deactivate soft-deletes an equipment item by setting is_active to false.
func (r *EquipmentRepo) deactivate(ctx context.Context, id uuid.UUID, tenantID uuid.UUID) error {
	tag, err := r.pool.Exec(ctx,
		`UPDATE equipment SET is_active = false, updated_at = NOW() WHERE id = $1 AND tenant_id = $2`,
		id, tenantID,
	)
	if err != nil {
		return fmt.Errorf("equipment_repo: deactivate: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

// Search performs a full-text search on equipment using German text search configuration.
func (r *EquipmentRepo) Search(ctx context.Context, tenantID uuid.UUID, query string, page int, perPage int) ([]*domain.Equipment, int64, error) {
	offset := (page - 1) * perPage

	ftsCondition := `tenant_id = $1 AND ` + notEndedLoan + ` AND to_tsvector('german', name || ' ' || COALESCE(description,'')) @@ plainto_tsquery('german', $2)`

	// Count query.
	var total int64
	countQuery := fmt.Sprintf(`SELECT COUNT(*) FROM equipment WHERE %s`, ftsCondition)
	err := r.pool.QueryRow(ctx, countQuery, tenantID, query).Scan(&total)
	if err != nil {
		return nil, 0, fmt.Errorf("equipment_repo: search count: %w", err)
	}

	// Data query.
	dataQuery := fmt.Sprintf(
		`SELECT %s FROM equipment WHERE %s ORDER BY created_at DESC,id DESC LIMIT $3 OFFSET $4`,
		equipmentColumns, ftsCondition,
	)

	rows, err := r.pool.Query(ctx, dataQuery, tenantID, query, perPage, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("equipment_repo: search query: %w", err)
	}
	defer rows.Close()

	var items []*domain.Equipment
	for rows.Next() {
		e, scanErr := scanEquipment(rows)
		if scanErr != nil {
			return nil, 0, fmt.Errorf("equipment_repo: search scan: %w", scanErr)
		}
		items = append(items, e)
	}
	if err = rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("equipment_repo: search rows: %w", err)
	}
	return items, total, r.attachHolds(ctx, tenantID, items...)
}

// nilIfEmpty returns nil if the string is empty, otherwise a pointer to it.
func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// nilIfEmptyJSON returns nil if the JSON is empty or null, otherwise the raw bytes.
func nilIfEmptyJSON(j json.RawMessage) []byte {
	if len(j) == 0 || string(j) == "null" {
		return nil
	}
	return []byte(j)
}
