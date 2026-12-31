package application

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// Resolve keeps missing identifiers separate from failed or ambiguous lookups.
// An empty kind searches all of them, as older queued scan events expect.
func (s *SessionService) Resolve(ctx context.Context, tenantID uuid.UUID, identifier, authHeader, kind string, project *uuid.UUID) (*ResolveResult, error) {
	if identifier == "" || (kind != "" && kind != "rfid" && kind != "barcode" && kind != "serial") {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Identifier oder Kennungsart ungültig")
	}
	if tenantID == uuid.Nil {
		return nil, apperrors.ErrUnauthorized
	}
	found, err := findEquipment(ctx, s.inventoryBaseURL, authHeader, identifier, kind, project)
	if apperrors.Is(err, apperrors.ErrNotFound) {
		return &ResolveResult{Found: false}, nil
	}
	if err != nil {
		return nil, err
	}
	if found.TenantID != tenantID {
		return nil, apperrors.New("INVENTORY_INVALID_RESPONSE", "Ungültige Antwort der Geräteverwaltung", http.StatusBadGateway)
	}
	return &ResolveResult{Found: true, Equipment: found.Raw, Source: "inventory"}, nil
}
