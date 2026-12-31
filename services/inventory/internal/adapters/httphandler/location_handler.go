package httphandler

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
	"io"
	"net/http"
	"strconv"
)

type LocationStore interface {
	ExecuteLocation(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, rental.LocationCommand, postgres.RentalVerifier) (*rental.LocationResult, error)
	LocationHistory(context.Context, uuid.UUID, uuid.UUID, int) ([]rental.LocationResult, error)
}
type LocationHandler struct {
	store      LocationStore
	references *RentalHandler
}

func (h *LocationHandler) Command(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	if claims.Role != "admin" && claims.Role != "manager" && claims.Role != "user" {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	id, err := stockEquipmentID(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	c, err := decodeLocationCommand(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	verify := func(ctx context.Context, kind string, id uuid.UUID) error {
		return h.references.verifyReference(ctx, r.Header.Get("Authorization"), claims.TenantID, kind, id)
	}
	result, err := h.store.ExecuteLocation(r.Context(), claims.TenantID, claims.UserID, id, c, verify)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
func (h *LocationHandler) History(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	id, err := stockEquipmentID(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		limit, err = strconv.Atoi(raw)
		if err != nil || limit < 1 || limit > 100 {
			apperrors.HandleError(w, apperrors.ErrBadRequest)
			return
		}
	}
	result, err := h.store.LocationHistory(r.Context(), claims.TenantID, id, limit)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
func decodeLocationCommand(r *http.Request) (rental.LocationCommand, error) {
	var c rental.LocationCommand
	raw, err := io.ReadAll(io.LimitReader(r.Body, 16385))
	if err != nil || len(raw) > 16384 {
		return c, apperrors.ErrBadRequest
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return c, apperrors.ErrBadRequest
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return c, apperrors.ErrBadRequest
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return c, apperrors.ErrBadRequest
	}
	for _, key := range []string{"from_location_id", "to_location_id"} {
		if _, ok := fields[key]; !ok {
			return c, apperrors.ErrBadRequest
		}
	}
	if key := r.Header.Get("Idempotency-Key"); key != "" {
		op, err := uuid.Parse(key)
		if err != nil || op == uuid.Nil || (c.OperationID != uuid.Nil && c.OperationID != op) {
			return c, apperrors.ErrBadRequest
		}
		c.OperationID = op
	}
	return c, postgres.ValidateLocationCommand(c)
}
