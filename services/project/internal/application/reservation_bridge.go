package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	stderrors "errors"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// reservationID is derived from the operation, so a repeated create addresses
// the same reservation.
func reservationID(tenant, operation uuid.UUID) uuid.UUID {
	return uuid.NewSHA1(tenant, []byte("reservation:"+operation.String()))
}

func reservationUnavailable() error {
	return apperrors.New("RENTAL_UNAVAILABLE", "Reservierungsabgleich ist momentan nicht verfügbar", 503)
}

func (s *ReservationService) CreateAuthoritative(ctx context.Context, auth string, tenant uuid.UUID, req CreateReservationRequest) (*domain.Reservation, error) {
	if req.OperationID == uuid.Nil || req.ProjectID == uuid.Nil || req.EquipmentID == uuid.Nil || req.Quantity <= 0 {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "operation_id, Projekt, Equipment und positive Menge erforderlich")
	}
	from, until, err := s.requestedPeriod(ctx, tenant, req)
	if err != nil {
		return nil, err
	}
	id := reservationID(tenant, req.OperationID)
	original := domain.Reservation{ID: id, TenantID: tenant, ProjectID: req.ProjectID, EquipmentID: req.EquipmentID, Quantity: req.Quantity, Status: rental.RequirementPending}
	original.SetPeriod(from, until)
	return s.executeReservation(ctx, auth, tenant, req.OperationID, "create", req, original)
}

// requestedPeriod reads exact times, whole days or the times of the project.
func (s *ReservationService) requestedPeriod(ctx context.Context, tenant uuid.UUID, req CreateReservationRequest) (time.Time, time.Time, error) {
	from, until := periodBounds(req.StartDate, req.EndDate, req.StartsAt, req.EndsAt)
	if from != "" || until != "" {
		return rental.ParseBounds(from, until)
	}
	project, err := s.projectRepo.GetByID(ctx, req.ProjectID, tenant)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	start, end := project.Occupancy()
	if start == nil || end == nil || !end.After(*start) {
		return time.Time{}, time.Time{}, invalidProject("Bitte einen Zeitraum angeben oder zuerst den Mietzeitraum im Projekt eintragen")
	}
	return *start, *end, nil
}

// periodBounds prefers an exact time over the date next to it.
func periodBounds(startDate, endDate, startsAt, endsAt string) (string, string) {
	from, until := startDate, endDate
	if startsAt != "" {
		from = startsAt
	}
	if endsAt != "" {
		until = endsAt
	}
	return from, until
}

// ChangePeriod gives one reservation its own times. A confirmed one only moves
// if the material is free then; otherwise it stays as it was.
func (s *ReservationService) ChangePeriod(ctx context.Context, auth string, id, tenant uuid.UUID, req UpdateReservationPeriodRequest) (*domain.Reservation, error) {
	if req.OperationID == uuid.Nil {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "operation_id erforderlich")
	}
	from, until, err := rental.ParseBounds(periodBounds(req.StartDate, req.EndDate, req.StartsAt, req.EndsAt))
	if err != nil {
		return nil, err
	}
	existing, err := s.GetAuthoritative(ctx, auth, id, tenant)
	if err != nil {
		return nil, err
	}
	return s.executeReservation(ctx, auth, tenant, req.OperationID, "period", reservationPeriod{id, from, until}, *existing)
}

type reservationPeriod struct {
	ID          uuid.UUID
	From, Until time.Time
}

func (s *ReservationService) UpdateAuthoritative(ctx context.Context, auth string, id, tenant uuid.UUID, req UpdateReservationStatusRequest, action string) (*domain.Reservation, error) {
	if req.OperationID == uuid.Nil || (req.Status != rental.RequirementPending && req.Status != rental.RequirementConfirmed && req.Status != rental.RequirementCancelled) {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "operation_id und gültiger Reservierungsstatus erforderlich")
	}
	// An acknowledged create may have no local projection after a failed commit.
	// The authoritative read also makes that reservation addressable for recovery.
	existing, err := s.GetAuthoritative(ctx, auth, id, tenant)
	if err != nil {
		return nil, err
	}
	return s.changeStatus(ctx, auth, tenant, req, action, *existing)
}

// changeStatus is for a reservation that was read a moment ago. The current
// revision is checked with the stock either way.
func (s *ReservationService) changeStatus(ctx context.Context, auth string, tenant uuid.UUID, req UpdateReservationStatusRequest, action string, known domain.Reservation) (*domain.Reservation, error) {
	return s.executeReservation(ctx, auth, tenant, req.OperationID, action, struct {
		ID      uuid.UUID
		Request UpdateReservationStatusRequest
	}{known.ID, req}, known)
}

func (s *ReservationService) executeReservation(ctx context.Context, auth string, tenant, op uuid.UUID, action string, request any, original domain.Reservation) (*domain.Reservation, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	journal, ok := s.reservationRepo.(domain.ReservationJournal)
	if !ok || s.core == nil {
		return nil, reservationUnavailable()
	}
	locker, ok := s.projectRepo.(domain.ProjectLocker)
	if !ok {
		return nil, reservationUnavailable()
	}
	encoded, err := json.Marshal(struct {
		Action string
		Body   any
	}{action, request})
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(encoded)
	hash := hex.EncodeToString(sum[:])
	var acknowledged *domain.Reservation
	err = locker.WithProjectLock(ctx, original.ProjectID, tenant, func(txctx context.Context) error {
		prepared, err := journal.FindOperation(txctx, tenant, op)
		if err != nil {
			return err
		}
		if prepared != nil && prepared.RequestHash != hash {
			return apperrors.Wrap(apperrors.ErrConflict, "Idempotency-Key wurde bereits für eine andere Reservierungsänderung verwendet")
		}
		if prepared == nil {
			// Freeze the core revision once, then durably commit it before sending HTTP.
			revision := int64(0)
			requirements, err := s.core.ListRequirements(txctx, auth, &original.ProjectID, &original.EquipmentID)
			if err != nil {
				return err
			}
			for _, current := range requirements {
				if current.ID == original.ID {
					if current.Kind != rental.RequirementReservation {
						return apperrors.ErrConflict
					}
					revision = current.Revision
					if action != "create" {
						original.Quantity = current.Quantity
						original.Status = current.Status
						original.SetPeriod(current.StartsAt, current.EndsAt)
					}
				}
			}
			status := rental.RequirementPending
			switch change := request.(type) {
			case reservationPeriod:
				status = original.Status
				if status == rental.RequirementCancelled {
					return apperrors.Wrap(apperrors.ErrConflict, "Die Reservierung ist storniert. Bitte neu reservieren.")
				}
				original.SetPeriod(change.From, change.Until)
			case struct {
				ID      uuid.UUID
				Request UpdateReservationStatusRequest
			}:
				status = change.Request.Status
			}
			command := rental.RequirementCommand{OperationID: op, RequirementID: original.ID, ProjectID: original.ProjectID, EquipmentID: original.EquipmentID, Kind: rental.RequirementReservation, Quantity: original.Quantity, StartsAt: original.StartsAt, EndsAt: original.EndsAt, Status: status, ExpectedRevision: revision}
			// Capture the original legacy row, rather than replacing history with a read overlay.
			local, e := s.reservationRepo.GetByID(txctx, original.ID, tenant)
			if e != nil && !apperrors.Is(e, apperrors.ErrNotFound) && !stderrors.Is(e, domain.ErrReservationNotFound) {
				return e
			}
			if e == nil && local.RentalRequirementID == nil {
				original = *local
			}
			prepared, err = journal.PrepareOperation(txctx, tenant, &domain.ReservationOperation{RequestHash: hash, Command: command, Original: original})
			if err != nil {
				return err
			}
		}
		result, err := s.core.ExecuteRequirement(txctx, auth, prepared.Command)
		if err != nil {
			return err
		}
		if result == nil || result.OperationID != op || result.Requirement.ID != original.ID || result.Requirement.ProjectID != original.ProjectID || result.Requirement.Kind != rental.RequirementReservation {
			return apperrors.New("RENTAL_INVALID_RESPONSE", "Ungültige Antwort beim Reservierungsabgleich", 502)
		}
		acknowledged = reservationFromRequirement(result.Requirement, tenant)
		acknowledged.OperationID = &result.OperationID
		acknowledged.CreatedAt = prepared.Original.CreatedAt
		if acknowledged.CreatedAt.IsZero() {
			acknowledged.CreatedAt = result.AcceptedAt
		}
		return journal.SaveProjection(txctx, acknowledged, result)
	})
	if err != nil {
		return nil, err
	}
	return acknowledged, nil
}
