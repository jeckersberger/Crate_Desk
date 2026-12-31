package application

import (
	"context"
	"errors"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

// ProcessRFIDGate uses an explicit gate operation and per-EPC stable event IDs.
func (s *ScanService) ProcessRFIDGate(ctx context.Context, tenantID, userID uuid.UUID, gate domain.RFIDGateEvent, auth ...string) (*domain.RFIDGateResult, error) {
	if gate.Direction != "in" && gate.Direction != "out" {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte Eingang oder Ausgang wählen.")
	}
	result := &domain.RFIDGateResult{MatchedItems: []domain.RFIDMatchedItem{}, UnknownTags: []string{}, AmbiguousTags: []string{}}
	if len(gate.DetectedTags) == 0 {
		return result, nil
	}
	rawID := gate.EventID
	if rawID == "" {
		rawID = gate.OperationID
	}
	id, err := stableID(rawID)
	if err != nil {
		return nil, err
	}
	action := domain.ActionCheckin
	if gate.Direction == "out" {
		action = domain.ActionCheckout
		if gate.ProjectID == nil || *gate.ProjectID == uuid.Nil {
			return nil, domain.ErrMissingProjectID
		}
	}
	seen := map[string]bool{}
	var events []BulkScanEvent
	var matches []domain.RFIDMatchedItem
	for _, tag := range gate.DetectedTags {
		if tag.EPC == "" || seen[tag.EPC] {
			continue
		}
		seen[tag.EPC] = true
		equipmentID, name, err := s.lookupEquipment(ctx, bearer(auth), "", tag.EPC, gate.ProjectID)
		if err != nil {
			var known *apperrors.AppError
			if errors.As(err, &known) && known.Code == codeAmbiguous {
				result.AmbiguousTags = append(result.AmbiguousTags, tag.EPC) // a person has to choose
				continue
			}
			if apperrors.Is(err, apperrors.ErrNotFound) {
				result.UnknownTags = append(result.UnknownTags, tag.EPC)
				continue
			}
			return nil, err
		}
		events = append(events, BulkScanEvent{EventID: uuid.NewSHA1(id, []byte("epc:"+tag.EPC)).String(),
			DeviceID: gate.DeviceID, EquipmentID: &equipmentID, RFIDTag: tag.EPC, Action: action,
			ProjectID: gate.ProjectID, Quantity: 1, Disposition: gate.Disposition})
		matches = append(matches, domain.RFIDMatchedItem{EPC: tag.EPC, EquipmentID: equipmentID, EquipmentName: name, Direction: gate.Direction})
	}
	if len(events) > 0 {
		if _, err := s.moveBatch(ctx, tenantID, userID, events, bearer(auth)); err != nil {
			return nil, err
		}
	}
	result.MatchedItems = matches
	result.ProcessedCount = len(matches)
	return result, nil
}

// lookupEquipment finds what was scanned, never by free text.
func (s *ScanService) lookupEquipment(ctx context.Context, auth, barcode, rfid string, project *uuid.UUID) (uuid.UUID, string, error) {
	kind, identifier := "barcode", barcode
	if identifier == "" {
		kind, identifier = "rfid", rfid
	}
	found, err := findEquipment(ctx, s.inventoryBaseURL, auth, identifier, kind, project)
	if err != nil {
		return uuid.Nil, "", err
	}
	return found.ID, found.Name, nil
}
