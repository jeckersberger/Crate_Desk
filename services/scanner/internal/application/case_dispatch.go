package application

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/scanner/internal/domain"
)

type CaseDispatchGateway interface {
	ExecuteCaseDispatch(context.Context, string, uuid.UUID, rental.CaseDispatchCommand) (*rental.CaseDispatchReceipt, error)
	ResolveCaseDispatch(context.Context, string, uuid.UUID, rental.CaseDispatchResolve) (*rental.CaseDispatchResolution, error)
}

func caseMovementAction(action string) bool { return action == "checkout" || action == "return" }

func invalidCaseReceipt() error {
	return apperrors.New("CASE_RECEIPT_INVALID", "Keine gültige Bestätigung der Kofferbuchung. Dieselbe Vorgangs-ID erneut senden.", http.StatusBadGateway)
}

func (s *ScanService) CaseDispatch(ctx context.Context, tenant, actor, target uuid.UUID, command rental.CaseDispatchCommand, auth string) (*domain.CaseDispatchResult, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	if target == uuid.Nil || command.OperationID == uuid.Nil || !caseMovementAction(command.Action) || command.ExpectedRevision < 1 {
		return nil, apperrors.ErrBadRequest
	}
	if s.caseGateway == nil {
		return nil, invalidCaseReceipt()
	}
	receipt, err := s.caseGateway.ExecuteCaseDispatch(ctx, auth, target, command)
	if err != nil {
		return nil, err
	}
	if err = validateCaseCommandReceipt(receipt, tenant, actor, target, command); err != nil {
		return nil, err
	}
	events, err := s.recordCaseDispatch(ctx, receipt)
	if err != nil {
		return nil, err
	}
	return &domain.CaseDispatchResult{Receipt: receipt, Events: events}, nil
}

func (s *ScanService) ResolveCaseDispatch(ctx context.Context, tenant, actor, operation uuid.UUID, command rental.CaseDispatchResolve, auth string) (*domain.CaseDispatchResolution, error) {
	if tenant == uuid.Nil || actor == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	var original rental.CaseDispatchCommand
	if operation == uuid.Nil || command.TargetID == nil || *command.TargetID == uuid.Nil || !caseMovementAction(command.Action) || json.Unmarshal(command.Command, &original) != nil || original.OperationID != operation || original.Action != command.Action || original.ExpectedRevision < 1 {
		return nil, apperrors.ErrBadRequest
	}
	if s.caseGateway == nil {
		return nil, invalidCaseReceipt()
	}
	resolution, err := s.caseGateway.ResolveCaseDispatch(ctx, auth, operation, command)
	if err != nil {
		return nil, err
	}
	if resolution == nil || resolution.TenantID != tenant || resolution.ActorID != actor || resolution.OperationID != operation || resolution.Action != command.Action || resolution.TargetID == nil || *resolution.TargetID != *command.TargetID || resolution.ResolvedAt.IsZero() {
		return nil, invalidCaseReceipt()
	}
	var returned rental.CaseDispatchCommand
	if json.Unmarshal(resolution.Command, &returned) != nil {
		return nil, invalidCaseReceipt()
	}
	got, err := json.Marshal(returned)
	want, marshalErr := json.Marshal(original)
	if err != nil || marshalErr != nil || !bytes.Equal(got, want) {
		return nil, invalidCaseReceipt()
	}
	events := []*domain.ScanEvent{}
	switch resolution.Outcome {
	case "cancelled":
		if resolution.Receipt != nil {
			return nil, invalidCaseReceipt()
		}
	case "accepted":
		if err = validateCaseCommandReceipt(resolution.Receipt, tenant, actor, *command.TargetID, original); err != nil {
			return nil, err
		}
		events, err = s.recordCaseDispatch(ctx, resolution.Receipt)
		if err != nil {
			return nil, err
		}
	default:
		return nil, invalidCaseReceipt()
	}
	return &domain.CaseDispatchResolution{Resolution: resolution, Events: events}, nil
}

func (s *ScanService) recordCaseDispatch(ctx context.Context, receipt *rental.CaseDispatchReceipt) ([]*domain.ScanEvent, error) {
	events, err := caseReceiptEvents(receipt)
	if err != nil {
		return nil, err
	}
	repo, ok := s.eventRepo.(domain.CaseEventRepository)
	if !ok {
		return nil, apperrors.New("SCAN_LOG_UNAVAILABLE", "Kofferbuchung bestätigt; dieselbe Vorgangs-ID erneut senden, um den Übergabebeleg zu speichern.", http.StatusServiceUnavailable)
	}
	stored, err := repo.RecordCaseDispatch(ctx, receipt, events)
	if err != nil {
		s.logger.Error().Err(err).Str("operation_id", receipt.OperationID.String()).Msg("accepted case movement requires scanner log retry")
		return nil, apperrors.New("SCAN_LOG_UNAVAILABLE", "Kofferbuchung bestätigt; dieselbe Vorgangs-ID erneut senden, um den Übergabebeleg zu speichern.", http.StatusServiceUnavailable)
	}
	return stored, nil
}
