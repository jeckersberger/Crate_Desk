package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

const bookingColumns = `
	id, assignment_id, crew_member_id, project_id, tenant_id,
	crew_member_name, crew_member_email, project_name, start_date, end_date,
	role, location, message, status, response_message, created_at, responded_at, expires_at`

type BookingRequestRepo struct{ pool *pgxpool.Pool }

func NewBookingRequestRepo(pool *pgxpool.Pool) *BookingRequestRepo {
	return &BookingRequestRepo{pool: pool}
}

func scanBooking(row pgx.Row) (*domain.CrewBookingRequest, error) {
	request := &domain.CrewBookingRequest{}
	var startDate, endDate *time.Time
	var role, location, message, responseMessage *string
	err := row.Scan(
		&request.ID, &request.AssignmentID, &request.CrewMemberID, &request.ProjectID, &request.TenantID,
		&request.CrewMemberName, &request.CrewMemberEmail, &request.ProjectName, &startDate, &endDate,
		&role, &location, &message, &request.Status, &responseMessage,
		&request.CreatedAt, &request.RespondedAt, &request.ExpiresAt,
	)
	if err != nil {
		return nil, err
	}
	if startDate != nil {
		request.StartDate = startDate.Format("2006-01-02")
	}
	if endDate != nil {
		request.EndDate = endDate.Format("2006-01-02")
	}
	if role != nil {
		request.Role = *role
	}
	if location != nil {
		request.Location = *location
	}
	if message != nil {
		request.Message = *message
	}
	if responseMessage != nil {
		request.ResponseMessage = *responseMessage
	}
	return request, nil
}

func (r *BookingRequestRepo) Create(ctx context.Context, request *domain.CrewBookingRequest, tokenHash []byte) error {
	query := `INSERT INTO crew_booking_requests (
		id, assignment_id, crew_member_id, project_id, tenant_id,
		crew_member_name, crew_member_email, project_name, start_date, end_date,
		role, location, message, token_hash, status, expires_at
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
	RETURNING created_at`
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		// Eine abgelaufene Anfrage darf eine neue nicht verhindern.
		if _, err := tx.Exec(ctx, `UPDATE crew_booking_requests SET status = 'expired'
			WHERE assignment_id = $1 AND tenant_id = $2 AND status = 'pending' AND expires_at <= NOW()`, request.AssignmentID, request.TenantID); err != nil {
			return fmt.Errorf("booking_request_repo: expire: %w", err)
		}
		err := tx.QueryRow(ctx, query,
			request.ID, request.AssignmentID, request.CrewMemberID, request.ProjectID, request.TenantID,
			request.CrewMemberName, request.CrewMemberEmail, request.ProjectName,
			nilIfEmpty(request.StartDate), nilIfEmpty(request.EndDate), nilIfEmpty(request.Role),
			nilIfEmpty(request.Location), nilIfEmpty(request.Message), tokenHash, request.Status, request.ExpiresAt,
		).Scan(&request.CreatedAt)
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return domain.ErrBookingAlreadyPending
		}
		if err != nil {
			return fmt.Errorf("booking_request_repo: create: %w", err)
		}
		return nil
	})
}

func (r *BookingRequestRepo) List(ctx context.Context, tenantID uuid.UUID) ([]*domain.CrewBookingRequest, error) {
	rows, err := r.pool.Query(ctx, fmt.Sprintf(
		`SELECT %s FROM crew_booking_requests WHERE tenant_id = $1 ORDER BY created_at DESC`, bookingColumns), tenantID)
	if err != nil {
		return nil, fmt.Errorf("booking_request_repo: list: %w", err)
	}
	defer rows.Close()
	items := make([]*domain.CrewBookingRequest, 0)
	for rows.Next() {
		item, scanErr := scanBooking(rows)
		if scanErr != nil {
			return nil, fmt.Errorf("booking_request_repo: list scan: %w", scanErr)
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (r *BookingRequestRepo) GetByTokenHash(ctx context.Context, tokenHash []byte) (*domain.CrewBookingRequest, error) {
	request, err := scanBooking(r.pool.QueryRow(ctx, fmt.Sprintf(
		`SELECT %s FROM crew_booking_requests WHERE token_hash = $1`, bookingColumns), tokenHash))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrBookingRequestNotFound
		}
		return nil, fmt.Errorf("booking_request_repo: get_by_token: %w", err)
	}
	return request, nil
}

func (r *BookingRequestRepo) Respond(ctx context.Context, tokenHash []byte, status, message string, respondedAt time.Time) (*domain.CrewBookingRequest, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("booking_request_repo: begin response: %w", err)
	}
	defer tx.Rollback(ctx)

	request, err := scanBooking(tx.QueryRow(ctx, fmt.Sprintf(
		`SELECT %s FROM crew_booking_requests WHERE token_hash = $1 FOR UPDATE`, bookingColumns), tokenHash))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, domain.ErrBookingRequestNotFound
		}
		return nil, fmt.Errorf("booking_request_repo: lock response: %w", err)
	}
	if request.Status != domain.BookingStatusPending {
		if request.Status == status && request.ResponseMessage == message {
			return request, tx.Commit(ctx)
		}
		switch request.Status {
		case domain.BookingStatusExpired:
			return nil, domain.ErrBookingRequestExpired
		case domain.BookingStatusWithdrawn:
			return nil, domain.ErrBookingWithdrawn
		}
		return nil, domain.ErrBookingAlreadyAnswered
	}
	if !respondedAt.Before(request.ExpiresAt) {
		return nil, domain.ErrBookingRequestExpired
	}

	_, err = tx.Exec(ctx, `UPDATE crew_booking_requests
		SET status = $2, response_message = NULLIF($3, ''), responded_at = $4
		WHERE token_hash = $1`, tokenHash, status, message, respondedAt)
	if err != nil {
		return nil, fmt.Errorf("booking_request_repo: update response: %w", err)
	}
	assignmentStatus := ""
	if status == domain.BookingStatusAccepted {
		assignmentStatus = domain.AssignmentStatusConfirmed
	} else if status == domain.BookingStatusDeclined {
		assignmentStatus = domain.AssignmentStatusCancelled
	}
	if assignmentStatus != "" {
		result, updateErr := tx.Exec(ctx, `UPDATE crew_assignments SET status = $1
			WHERE id = $2 AND tenant_id = $3`, assignmentStatus, request.AssignmentID, request.TenantID)
		if updateErr != nil {
			return nil, fmt.Errorf("booking_request_repo: update assignment: %w", updateErr)
		}
		if result.RowsAffected() != 1 {
			return nil, domain.ErrAssignmentNotFound
		}
	}
	request.Status = status
	request.ResponseMessage = message
	request.RespondedAt = &respondedAt
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("booking_request_repo: commit response: %w", err)
	}
	return request, nil
}

var _ domain.BookingRequestRepository = (*BookingRequestRepo)(nil)
