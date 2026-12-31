package application

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

// RentalGateway accepts physical commands before the scanner records success.
type RentalGateway interface {
	Execute(context.Context, string, rental.Command) (*rental.Result, error)
	ListEquipment(context.Context, string, uuid.UUID) ([]rental.Allocation, error)
}

func bearer(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

func clientID(eventID, operationID string, index int) (string, error) {
	if eventID != "" {
		if _, err := stableID(eventID); err != nil {
			return "", err
		}
		return eventID, nil
	}
	id, err := stableID(operationID)
	if err != nil {
		return "", err
	}
	return uuid.NewSHA1(id, []byte(fmt.Sprintf("item:%d", index))).String(), nil
}

func stableID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, apperrors.Wrap(apperrors.ErrBadRequest, "Die Vorgangsnummer der Buchung fehlt oder ist ungültig. Bitte erneut scannen.")
	}
	return id, nil
}

func physicalAction(action string) bool {
	return action == domain.ActionCheckout || action == domain.ActionCheckin || action == domain.ActionAdhocBooking
}

func normalizeMovement(ev *BulkScanEvent) error {
	if _, err := stableID(ev.EventID); err != nil {
		return err
	}
	if err := storable(ev); err != nil {
		return err
	}
	if ev.LocationID != nil && (*ev.LocationID == uuid.Nil || ev.SourceUnassigned) {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Bitte entweder einen gültigen Lagerplatz oder „Nicht zugeordnet“ wählen.")
	}
	if ev.Action == domain.ActionCheckin && ev.SourceUnassigned {
		return apperrors.Wrap(apperrors.ErrBadRequest, "„Nicht zugeordnet“ ist nur bei der Ausgabe möglich.")
	}
	if ev.Quantity < 0 {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Die Menge muss größer als 0 sein.")
	}
	if ev.Quantity == 0 {
		ev.Quantity = 1
	}
	if (ev.EquipmentID == nil || *ev.EquipmentID == uuid.Nil) && ev.Barcode == "" && ev.RFIDTag == "" {
		return domain.ErrMissingIdentifier
	}
	if ev.ProjectID != nil && *ev.ProjectID == uuid.Nil {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Das Projekt ist ungültig. Bitte die Auswahl prüfen.")
	}
	if ev.AllocationID != nil && *ev.AllocationID == uuid.Nil {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Die Reservierung ist ungültig. Bitte neu laden.")
	}
	if ev.Action != domain.ActionCheckin && ev.ProjectID == nil {
		return domain.ErrMissingProjectID
	}
	if ev.ConditionRating != nil && (*ev.ConditionRating < 1 || *ev.ConditionRating > 5) {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Die Zustandsbewertung muss zwischen 1 und 5 liegen.")
	}
	if ev.Action == domain.ActionCheckin {
		if ev.Disposition == "" {
			ev.Disposition = rental.Serviceable
			if ev.ConditionRating != nil && *ev.ConditionRating <= 2 {
				ev.Disposition = rental.Damaged
			}
		}
		if ev.Disposition != rental.Serviceable && ev.Disposition != rental.Damaged {
			return apperrors.Wrap(apperrors.ErrBadRequest, "Bitte „einsatzbereit“ oder „beschädigt“ wählen.")
		}
	} else if ev.Disposition != "" {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Der Zustand kann nur bei der Rückgabe angegeben werden.")
	}
	return nil
}

func (s *ScanService) Checkout(ctx context.Context, tenantID, userID uuid.UUID, req CheckoutRequest, auth ...string) ([]*domain.ScanEvent, error) {
	if req.ProjectID == uuid.Nil {
		return nil, domain.ErrMissingProjectID
	}
	events := make([]BulkScanEvent, 0, len(req.Items))
	for i, item := range req.Items {
		id, err := clientID(item.EventID, req.OperationID, i)
		if err != nil {
			return nil, err
		}
		events = append(events, BulkScanEvent{EventID: id, DeviceID: req.DeviceID, EquipmentID: &item.EquipmentID,
			Barcode: item.Barcode, RFIDTag: item.RFIDTag, Action: domain.ActionCheckout, ProjectID: &req.ProjectID, Quantity: item.Quantity, AllocationID: item.AllocationID, LocationID: item.LocationID, SourceUnassigned: item.SourceUnassigned})
	}
	return s.moveBatch(ctx, tenantID, userID, events, bearer(auth))
}

func (s *ScanService) Checkin(ctx context.Context, tenantID, userID uuid.UUID, req CheckinRequest, auth ...string) ([]*domain.ScanEvent, error) {
	events := make([]BulkScanEvent, 0, len(req.Items))
	for i, item := range req.Items {
		id, err := clientID(item.EventID, req.OperationID, i)
		if err != nil {
			return nil, err
		}
		events = append(events, BulkScanEvent{EventID: id, DeviceID: req.DeviceID, EquipmentID: &item.EquipmentID,
			Barcode: item.Barcode, RFIDTag: item.RFIDTag, Action: domain.ActionCheckin, ProjectID: req.ProjectID, Quantity: item.Quantity,
			LocationID: item.LocationID, ConditionRating: item.ConditionRating, ConditionNotes: item.ConditionNotes, Disposition: item.Disposition, AllocationID: item.AllocationID, SourceUnassigned: item.SourceUnassigned})
	}
	return s.moveBatch(ctx, tenantID, userID, events, bearer(auth))
}

func (s *ScanService) AdhocBooking(ctx context.Context, tenantID, userID uuid.UUID, req AdhocBookingRequest, auth ...string) (*domain.ScanEvent, error) {
	if req.EquipmentID == nil && req.Barcode == "" && req.RFIDTag == "" {
		return nil, domain.ErrMissingIdentifier
	}
	id, err := clientID(req.EventID, req.OperationID, 0)
	if err != nil {
		return nil, err
	}
	events, err := s.moveBatch(ctx, tenantID, userID, []BulkScanEvent{{EventID: id, DeviceID: req.DeviceID,
		EquipmentID: req.EquipmentID, Barcode: req.Barcode, RFIDTag: req.RFIDTag, ProjectID: req.ProjectID, AllocationID: req.AllocationID,
		SourceUnassigned: req.SourceUnassigned, Quantity: req.Quantity, Action: domain.ActionAdhocBooking, ConditionNotes: req.ConditionNotes,
		LocationID: req.LocationID, ConditionRating: req.ConditionRating, GPSLat: req.GPSLat, GPSLng: req.GPSLng}}, bearer(auth))
	if err != nil {
		return nil, err
	}
	return events[0], nil
}

func (s *ScanService) moveBatch(ctx context.Context, tenantID, userID uuid.UUID, input []BulkScanEvent, auth string) ([]*domain.ScanEvent, error) {
	if len(input) == 0 {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte mindestens ein Gerät angeben.")
	}
	for i := range input {
		if err := normalizeMovement(&input[i]); err != nil {
			return nil, err
		}
	}
	events := make([]*domain.ScanEvent, 0, len(input))
	for _, ev := range input {
		event, _, err := s.move(ctx, tenantID, userID, ev, auth)
		if err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, nil
}

// move deliberately ignores legacy processed_events: those rows did not prove a
// stock movement. Core idempotency must accept the command on every replay.
func (s *ScanService) move(ctx context.Context, tenantID, userID uuid.UUID, ev BulkScanEvent, auth string) (*domain.ScanEvent, bool, error) {
	if s.rentalGateway == nil {
		return nil, false, apperrors.New("RENTAL_UNAVAILABLE", "Die Bestandsbuchung ist gerade nicht erreichbar. Bitte später erneut versuchen.", http.StatusServiceUnavailable)
	}
	if ev.EquipmentID == nil || *ev.EquipmentID == uuid.Nil {
		id, _, err := s.lookupEquipment(ctx, auth, ev.Barcode, ev.RFIDTag, ev.ProjectID)
		if err != nil {
			return nil, false, err
		}
		ev.EquipmentID = &id
	}
	clientEventID, _ := stableID(ev.EventID)
	serverID := uuid.NewSHA1(uuid.NameSpaceOID, []byte(tenantID.String()+":"+clientEventID.String()))
	action := ev.Action
	if action == domain.ActionAdhocBooking {
		action = rental.Checkout
	}
	result, err := s.rentalGateway.Execute(ctx, auth, rental.Command{OperationID: serverID, Action: action,
		ProjectID: ev.ProjectID, EquipmentID: *ev.EquipmentID, Quantity: ev.Quantity, AllocationID: ev.AllocationID,
		LocationID: ev.LocationID, SourceUnassigned: ev.SourceUnassigned, Disposition: ev.Disposition, Notes: ev.ConditionNotes})
	if err != nil {
		return nil, false, err
	}
	if result == nil {
		return nil, false, apperrors.New("RENTAL_INVALID_RESPONSE", "Die Bestandsbuchung hat keine gültige Bestätigung geliefert. Bitte denselben Vorgang erneut senden.", http.StatusBadGateway)
	}
	// The rental authority resolves an optional return project from outstanding custody.
	projectID := result.Allocation.ProjectID
	event := scanEvent(tenantID, userID, serverID, ev)
	event.ProjectID = &projectID
	event.FromLocationID = result.FromLocationID
	event.ToLocationID = result.ToLocationID
	event.StockRevision = result.StockRevision
	event.SourceUnassigned = ev.SourceUnassigned
	created, err := s.eventRepo.CreateIfAbsent(ctx, event)
	if err != nil {
		s.logger.Error().Err(err).Str("operation_id", serverID.String()).Msg("accepted rental command requires scanner log retry")
		return nil, false, apperrors.New("SCAN_LOG_UNAVAILABLE", "Die Buchung ist erfolgt, aber noch nicht im Scan-Protokoll. Bitte denselben Vorgang erneut senden.", http.StatusServiceUnavailable)
	}
	_ = s.eventRepo.MarkEventProcessed(ctx, clientEventID, tenantID, ev.Action, ev.Barcode)
	if ev.DeviceID != "" {
		_ = s.deviceRepo.UpdateLastSeen(ctx, tenantID, ev.DeviceID)
	}
	return event, created, nil
}

func scanEvent(tenantID, userID, id uuid.UUID, ev BulkScanEvent) *domain.ScanEvent {
	now := time.Now()
	if ev.Timestamp.IsZero() {
		ev.Timestamp = now
	}
	return &domain.ScanEvent{ID: id, TenantID: tenantID, UserID: userID, DeviceID: ev.DeviceID,
		Barcode: ev.Barcode, RFIDTag: ev.RFIDTag, EquipmentID: ev.EquipmentID, Action: ev.Action, ProjectID: ev.ProjectID,
		LocationID: ev.LocationID, ConditionRating: ev.ConditionRating, ConditionNotes: ev.ConditionNotes, AllocationID: ev.AllocationID,
		GPSLat: ev.GPSLat, GPSLng: ev.GPSLng, Timestamp: ev.Timestamp, SyncedAt: now, Quantity: ev.Quantity, Disposition: ev.Disposition}
}
