package application

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

// Outcome of a single position. Every position can be sent again under its own event_id at any time;
// a booked one is then recognised and never booked twice.
const (
	BulkBooked        = "booked"         // accepted by this request
	BulkAlreadyBooked = "already_booked" // accepted by an earlier request with the same event_id
	BulkRejected      = "rejected"       // decided against; nothing was booked for this position
	BulkUnclear       = "unclear"        // no reliable answer; send the same event_id again
	BulkNotProcessed  = "not_processed"  // not attempted after an unclear position; send again
)

// BulkSync books every position on its own and reports one result per event, in the order received.
// The rental core has no command for several positions, so all-or-nothing cannot be promised here.
// Malformed requests are refused as a whole before anything is booked. A request with one position,
// or one without any decision, answers with the error itself.
func (s *ScanService) BulkSync(ctx context.Context, tenantID, userID uuid.UUID, req BulkSyncRequest, auth ...string) (*BulkSyncResponse, error) {
	if err := validateBulk(req.Events); err != nil {
		return nil, err
	}
	result := &BulkSyncResponse{Total: len(req.Events), Events: make([]*domain.ScanEvent, 0), Results: make([]BulkEventResult, len(req.Events))}
	for i, ev := range req.Events {
		result.Results[i] = BulkEventResult{EventID: ev.EventID, Status: BulkNotProcessed}
	}
	decided := false
	for i, ev := range req.Events {
		accepted, created, err := s.bookPosition(ctx, tenantID, userID, ev, bearer(auth))
		if err != nil {
			refusal := definitive(err)
			if len(req.Events) == 1 || (refusal == nil && !decided) {
				return nil, err
			}
			if refusal == nil {
				s.logger.Error().Err(err).Str("event_id", ev.EventID).Msg("bulk position unclear, remaining positions not processed")
				result.Results[i].Status = BulkUnclear
				return result, nil
			}
			decided = true
			result.Rejected++
			result.Results[i] = BulkEventResult{EventID: ev.EventID, Status: BulkRejected, Code: refusal.Code, Message: refusal.Message}
			continue
		}
		decided = true
		if accepted != nil {
			result.Events = append(result.Events, accepted)
		}
		if created {
			result.Inserted++
			result.Results[i].Status = BulkBooked
		} else {
			result.Skipped++
			result.Results[i].Status = BulkAlreadyBooked
		}
	}
	return result, nil
}

// bookPosition returns the receipt for physical movements and nil for mere observations.
func (s *ScanService) bookPosition(ctx context.Context, tenantID, userID uuid.UUID, ev BulkScanEvent, auth string) (*domain.ScanEvent, bool, error) {
	if physicalAction(ev.Action) {
		return s.move(ctx, tenantID, userID, ev, auth)
	}
	created, err := s.recordObservation(ctx, tenantID, userID, ev)
	return nil, created, err
}

// definitive returns the refusal if the answer decides this position. Sign-in, permission, rate limit
// and server errors say nothing about whether an earlier attempt was booked.
func definitive(err error) *apperrors.AppError {
	var appErr *apperrors.AppError
	if !errors.As(err, &appErr) {
		return nil
	}
	switch appErr.HTTPStatus {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity:
		return appErr
	}
	return nil
}

func validateBulk(events []BulkScanEvent) error {
	seen := make(map[uuid.UUID]bool, len(events))
	for i := range events {
		ev := &events[i]
		if !domain.ValidAction(ev.Action) {
			return domain.ErrInvalidAction
		}
		if physicalAction(ev.Action) {
			if err := normalizeMovement(ev); err != nil {
				return err
			}
		} else if err := storable(ev); err != nil {
			return err
		}
		if ev.EventID == "" {
			continue
		}
		id, err := stableID(ev.EventID)
		if err != nil {
			return apperrors.Wrap(apperrors.ErrBadRequest, "Die Scan-Kennung ist ungültig. Bitte erneut scannen.")
		}
		if seen[id] {
			return apperrors.Wrap(apperrors.ErrBadRequest, "Ein Scan wurde doppelt übermittelt. Bitte erneut senden.")
		}
		seen[id] = true
	}
	return nil
}

// storable rejects what the scan history cannot hold. A movement accepted by the rental core could
// otherwise never be logged and would stay unclear forever.
func storable(ev *BulkScanEvent) error {
	for _, text := range []string{ev.DeviceID, ev.Barcode, ev.RFIDTag} {
		if utf8.RuneCountInString(text) > 255 {
			return apperrors.Wrap(apperrors.ErrBadRequest, "Gerätekennung, Barcode und RFID-Tag dürfen höchstens 255 Zeichen lang sein.")
		}
	}
	if strings.ContainsRune(ev.DeviceID+ev.Barcode+ev.RFIDTag+ev.ConditionNotes, 0) {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Der Text enthält ungültige Zeichen. Bitte korrigieren.")
	}
	if ev.Quantity < 0 || ev.Quantity > math.MaxInt32 {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Die Menge ist ungültig. Bitte prüfen.")
	}
	if ev.Disposition != "" && ev.Disposition != rental.Serviceable && ev.Disposition != rental.Damaged {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Bitte „einsatzbereit“ oder „beschädigt“ wählen.")
	}
	if ev.ConditionRating != nil && (*ev.ConditionRating < 0 || *ev.ConditionRating > 5) {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Die Zustandsbewertung muss zwischen 1 und 5 liegen.")
	}
	if (ev.GPSLat != nil && math.Abs(*ev.GPSLat) > 90) || (ev.GPSLng != nil && math.Abs(*ev.GPSLng) > 180) {
		return apperrors.Wrap(apperrors.ErrBadRequest, "Die GPS-Position ist ungültig.")
	}
	return nil
}

func (s *ScanService) recordObservation(ctx context.Context, tenantID, userID uuid.UUID, ev BulkScanEvent) (bool, error) {
	clientEventID := uuid.Nil
	var exists bool
	var err error
	if ev.EventID != "" {
		clientEventID, _ = uuid.Parse(ev.EventID)
		exists, err = s.eventRepo.IsEventProcessed(ctx, clientEventID, tenantID)
	} else {
		exists, err = s.eventRepo.ExistsByDedup(ctx, tenantID, ev.DeviceID, ev.Timestamp)
	}
	if err != nil {
		return false, fmt.Errorf("bulk observation dedup: %w", err)
	}
	if exists {
		return false, nil
	}
	id := uuid.New()
	if clientEventID != uuid.Nil {
		id = uuid.NewSHA1(uuid.NameSpaceOID, []byte(tenantID.String()+":"+clientEventID.String()))
	}
	event := scanEvent(tenantID, userID, id, ev)
	created := true
	if clientEventID != uuid.Nil {
		created, err = s.eventRepo.CreateIfAbsent(ctx, event)
	} else {
		err = s.eventRepo.Create(ctx, event)
	}
	if err != nil {
		return false, fmt.Errorf("bulk observation insert: %w", err)
	}
	if clientEventID != uuid.Nil {
		_ = s.eventRepo.MarkEventProcessed(ctx, clientEventID, tenantID, ev.Action, ev.Barcode)
	}
	if ev.DeviceID != "" {
		_ = s.deviceRepo.UpdateLastSeen(ctx, tenantID, ev.DeviceID)
	}
	return created, nil
}
