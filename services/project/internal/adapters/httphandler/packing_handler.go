package httphandler

import (
	"bytes"
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"io"
	"net/http"
)

func (h *PacklistHandler) packingIDs(r *http.Request) (uuid.UUID, uuid.UUID, uuid.UUID, error) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		return uuid.Nil, uuid.Nil, uuid.Nil, apperrors.ErrUnauthorized
	}
	packlist, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return uuid.Nil, uuid.Nil, uuid.Nil, err
	}
	item := uuid.Nil
	if raw := chi.URLParam(r, "itemId"); raw != "" {
		item, err = parseUUID(raw)
		if err != nil {
			return uuid.Nil, uuid.Nil, uuid.Nil, err
		}
	}
	return claims.TenantID, packlist, item, nil
}
func (h *PacklistHandler) changePacking(w http.ResponseWriter, r *http.Request, action string) {
	tenant, packlist, item, err := h.packingIDs(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	var req application.PackingChange
	if err := decodePackingChange(r, action, &req); err != nil {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	op, err := operationID(r, req.OperationID)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	req.OperationID = op
	ack, err := h.packlistService.ChangePacking(r.Context(), r.Header.Get("Authorization"), tenant, packlist, item, action, req)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if action == "bind" {
		response.Created(w, ack)
	} else {
		response.Success(w, ack)
	}
}
func (h *PacklistHandler) AddItem(w http.ResponseWriter, r *http.Request) {
	h.changePacking(w, r, "bind")
}
func (h *PacklistHandler) UpdateItemPacked(w http.ResponseWriter, r *http.Request) {
	h.changePacking(w, r, "set_packed")
}
func (h *PacklistHandler) ReconcileItem(w http.ResponseWriter, r *http.Request) {
	h.changePacking(w, r, "reconcile")
}
func (h *PacklistHandler) RemoveItem(w http.ResponseWriter, r *http.Request) {
	h.changePacking(w, r, "unbind")
}
func (h *PacklistHandler) MoveItem(w http.ResponseWriter, r *http.Request) {
	tenant, packlist, item, err := h.packingIDs(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	var req application.PackingMovement
	if err := decodePackingBody(r, &req); err != nil {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	op, err := operationID(r, req.OperationID)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	req.OperationID = op
	ack, err := h.packlistService.MovePacking(r.Context(), r.Header.Get("Authorization"), tenant, packlist, item, req)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, ack)
}
func (h *PacklistHandler) rejectLegacyPacking(w http.ResponseWriter, r *http.Request, bulk bool) {
	tenant, packlist, item, err := h.packingIDs(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	ids := []uuid.UUID{item}
	if bulk {
		var req application.BulkUpdateItemStatusRequest
		if err := decodePackingBody(r, &req); err != nil {
			apperrors.HandleError(w, apperrors.ErrBadRequest)
			return
		}
		ids = req.ItemIDs
	}
	err = h.packlistService.ValidatePackingMembers(r.Context(), tenant, packlist, ids)
	apperrors.HandleError(w, err)
}
func (h *PacklistHandler) UpdateItemReturned(w http.ResponseWriter, r *http.Request) {
	h.rejectLegacyPacking(w, r, false)
}
func (h *PacklistHandler) UpdateItemStatus(w http.ResponseWriter, r *http.Request) {
	h.rejectLegacyPacking(w, r, false)
}
func (h *PacklistHandler) BulkUpdateItemStatus(w http.ResponseWriter, r *http.Request) {
	h.rejectLegacyPacking(w, r, true)
}

func decodePackingBody(r *http.Request, value any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 65537))
	dec.DisallowUnknownFields()
	if err := dec.Decode(value); err != nil {
		return err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return apperrors.ErrBadRequest
	}
	return nil
}
func decodePackingChange(r *http.Request, action string, value *application.PackingChange) error {
	var fields map[string]json.RawMessage
	if err := decodePackingBody(r, &fields); err != nil {
		return err
	}
	allowed := map[string]bool{"operation_id": true}
	switch action {
	case "bind", "reconcile":
		allowed["allocation_id"] = true
	case "set_packed":
		allowed["quantity_packed"] = true
		allowed["expected_revision"] = true
	case "unbind":
		allowed["expected_revision"] = true
	}
	for key := range fields {
		if !allowed[key] {
			return apperrors.ErrBadRequest
		}
	}
	if action == "set_packed" {
		if raw, ok := fields["quantity_packed"]; !ok || string(raw) == "null" {
			return apperrors.ErrBadRequest
		}
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	return dec.Decode(value)
}
