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
)

type StockStore interface {
	Stock(context.Context, uuid.UUID, uuid.UUID) (*rental.StockSnapshot, error)
	ExecuteStock(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, rental.StockCommand) (*rental.StockResult, error)
	StockHistory(context.Context, uuid.UUID, uuid.UUID) ([]rental.StockHistoryEntry, error)
}
type StockHandler struct{ store StockStore }

func NewStockHandler(store StockStore) *StockHandler { return &StockHandler{store: store} }
func stockEquipmentID(r *http.Request) (uuid.UUID, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || id == uuid.Nil {
		return uuid.Nil, apperrors.ErrBadRequest
	}
	return id, nil
}
func (h *StockHandler) Get(w http.ResponseWriter, r *http.Request) {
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
	result, err := h.store.Stock(r.Context(), claims.TenantID, id)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
func (h *StockHandler) History(w http.ResponseWriter, r *http.Request) {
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
	result, err := h.store.StockHistory(r.Context(), claims.TenantID, id)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
func (h *StockHandler) Command(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	if claims.Role != "admin" && claims.Role != "manager" {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	id, err := stockEquipmentID(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	command, err := decodeStockCommand(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, err := h.store.ExecuteStock(r.Context(), claims.TenantID, claims.UserID, id, command)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
func decodeStockCommand(r *http.Request) (rental.StockCommand, error) {
	var c rental.StockCommand
	var fields map[string]json.RawMessage
	body, readErr := io.ReadAll(io.LimitReader(r.Body, 16385))
	if readErr != nil || len(body) > 16384 {
		return c, apperrors.ErrBadRequest
	}
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(&fields); err != nil {
		return c, apperrors.ErrBadRequest
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return c, apperrors.ErrBadRequest
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return c, apperrors.ErrBadRequest
	}
	decoder = json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return c, apperrors.ErrBadRequest
	}
	allowed := map[string]bool{"operation_id": true, "action": true, "expected_revision": true, "reason": true}
	if c.Action == rental.ReconcileStock {
		for _, key := range []string{"quantity_total", "quantity_available", "quantity_blocked", "condition", "service_state"} {
			allowed[key] = true
		}
	} else if c.Action == rental.ReleaseRepaired {
		allowed["quantity"] = true
		allowed["source_location_id"] = true
	}
	for key, value := range fields {
		if !allowed[key] || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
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
	return c, postgres.ValidateStockCommand(c)
}
