package httphandler

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
	"io"
	"net/http"
	"unicode/utf8"
)

type WarehouseBookingStore interface {
	ExecuteWarehouse(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, rental.WarehouseCommand, postgres.RentalVerifier) (*rental.WarehouseReceipt, error)
	ResolveWarehouse(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID, rental.WarehouseResolve) (*rental.WarehouseResolution, error)
	WarehouseHistory(context.Context, uuid.UUID, uuid.UUID, int, int) ([]rental.WarehouseReceipt, int64, error)
}
type WarehouseBookingHandler struct {
	store      WarehouseBookingStore
	references *RentalHandler
}

func (h *WarehouseBookingHandler) Command(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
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
	c, err := decodeWarehouseBody(r, false)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	verify := func(ctx context.Context, kind string, location uuid.UUID) error {
		return h.references.verifyReference(ctx, r.Header.Get("Authorization"), claims.TenantID, kind, location)
	}
	receipt, err := h.store.ExecuteWarehouse(r.Context(), claims.TenantID, claims.UserID, id, c, verify)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, receipt)
}
func (h *WarehouseBookingHandler) Resolve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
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
	op, err := parseUUID(chi.URLParam(r, "operation_id"))
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	c, err := decodeWarehouseBody(r, true)
	if err != nil || op != c.OperationID {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	result, err := h.store.ResolveWarehouse(r.Context(), claims.TenantID, claims.UserID, id, op, rental.WarehouseResolve{Command: c})
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
func (h *WarehouseBookingHandler) History(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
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
	page, perPage, err := transferPage(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, total, err := h.store.WarehouseHistory(r.Context(), claims.TenantID, id, page, perPage)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.SuccessWithMeta(w, result, response.Meta{Page: page, PerPage: perPage, Total: total})
}
func decodeWarehouseBody(r *http.Request, resolve bool) (c rental.WarehouseCommand, err error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 16385))
	if err != nil || len(raw) > 16384 || !utf8.Valid(raw) {
		return c, apperrors.ErrBadRequest
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if err = transferJSONValue(d); err != nil {
		return c, apperrors.ErrBadRequest
	}
	if d.Decode(new(any)) != io.EOF {
		return c, apperrors.ErrBadRequest
	}
	if resolve {
		var fields map[string]json.RawMessage
		if json.Unmarshal(raw, &fields) != nil || caseFields(fields, []string{"command"}, nil, nil) != nil {
			return c, apperrors.ErrBadRequest
		}
		raw = fields["command"]
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || caseFields(fields, []string{"operation_id", "action", "expected_revision", "location_id", "quantity", "condition", "reason", "reference"}, nil, []string{"location_id"}) != nil {
		return c, apperrors.ErrBadRequest
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&c) != nil {
		return c, apperrors.ErrBadRequest
	}
	if header := r.Header.Get("Idempotency-Key"); header != "" {
		id, e := uuid.Parse(header)
		if e != nil || id == uuid.Nil || id != c.OperationID {
			return c, apperrors.ErrBadRequest
		}
	}
	return c, postgres.ValidateWarehouseCommand(c)
}
