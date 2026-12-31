package httphandler

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/pkg/common/rfid"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
)

type RFIDStore interface {
	RFID(context.Context, uuid.UUID, uuid.UUID) (*rfid.Snapshot, error)
	ExecuteRFID(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, rfid.Command) (*rfid.Result, error)
}

type RFIDHandler struct{ store RFIDStore }

func NewRFIDHandler(store RFIDStore) *RFIDHandler { return &RFIDHandler{store: store} }

func (h *RFIDHandler) Get(w http.ResponseWriter, r *http.Request) {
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
	result, err := h.store.RFID(r.Context(), claims.TenantID, id)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}

func (h *RFIDHandler) Command(w http.ResponseWriter, r *http.Request) {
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
	c, err := decodeRFIDCommand(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	result, err := h.store.ExecuteRFID(r.Context(), claims.TenantID, claims.UserID, id, c)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}

func decodeRFIDCommand(r *http.Request) (rfid.Command, error) {
	var c rfid.Command
	body, err := io.ReadAll(io.LimitReader(r.Body, 16385))
	if err != nil || len(body) > 16384 {
		return c, apperrors.ErrBadRequest
	}
	var fields map[string]json.RawMessage
	decoder := json.NewDecoder(bytes.NewReader(body))
	if err := decoder.Decode(&fields); err != nil || fields == nil {
		return c, apperrors.ErrBadRequest
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return c, apperrors.ErrBadRequest
	}
	allowed := map[string]bool{"operation_id": true, "action": true, "expected_revision": true, "reason": true, "rfid_tag": true}
	for key, value := range fields {
		if !allowed[key] || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return c, apperrors.ErrBadRequest
		}
	}
	raw, _ := json.Marshal(fields)
	decoder = json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&c); err != nil {
		return c, apperrors.ErrBadRequest
	}
	if _, present := fields["rfid_tag"]; present && c.Action != rfid.Bind {
		return c, apperrors.ErrBadRequest
	}
	if key := r.Header.Get("Idempotency-Key"); key != "" {
		op, err := uuid.Parse(key)
		if err != nil || op == uuid.Nil || (c.OperationID != uuid.Nil && c.OperationID != op) {
			return c, apperrors.ErrBadRequest
		}
		c.OperationID = op
	}
	_, err = postgres.ValidateRFIDCommand(c)
	return c, err
}
