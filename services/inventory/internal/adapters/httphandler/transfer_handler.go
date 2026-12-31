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

type TransferStore interface {
	CreateTransfer(context.Context, uuid.UUID, uuid.UUID, rental.TransferCreate, postgres.RentalVerifier) (*rental.TransferResult, error)
	ExecuteTransfer(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, rental.TransferCommand, postgres.RentalVerifier) (*rental.TransferResult, error)
	TransferDetail(context.Context, uuid.UUID, uuid.UUID) (*rental.TransferDetail, error)
	ListTransfers(context.Context, uuid.UUID, int, int) ([]rental.TransferHeader, int64, error)
	TransferHistory(context.Context, uuid.UUID, uuid.UUID, int, int) ([]rental.TransferResult, int64, error)
}
type TransferHandler struct {
	store      TransferStore
	references *RentalHandler
}

func transferPage(r *http.Request) (int, int, error) {
	page, perPage := 1, 20
	for key, target := range map[string]*int{"page": &page, "per_page": &perPage} {
		if raw := r.URL.Query().Get(key); raw != "" {
			value, err := strconv.Atoi(raw)
			if err != nil {
				return 0, 0, apperrors.ErrBadRequest
			}
			*target = value
		}
	}
	if page < 1 || page > 1000000 || perPage < 1 || perPage > 100 {
		return 0, 0, apperrors.ErrBadRequest
	}
	return page, perPage, nil
}
func (h *TransferHandler) List(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	page, perPage, err := transferPage(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	data, total, err := h.store.ListTransfers(r.Context(), claims.TenantID, page, perPage)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.SuccessWithMeta(w, data, response.Meta{Page: page, PerPage: perPage, Total: total})
}
func (h *TransferHandler) History(w http.ResponseWriter, r *http.Request) {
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
	data, total, err := h.store.TransferHistory(r.Context(), claims.TenantID, id, page, perPage)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.SuccessWithMeta(w, data, response.Meta{Page: page, PerPage: perPage, Total: total})
}
func (h *TransferHandler) Detail(w http.ResponseWriter, r *http.Request) {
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
	data, err := h.store.TransferDetail(r.Context(), claims.TenantID, id)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, data)
}
func (h *TransferHandler) Create(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	if claims.Role != "admin" && claims.Role != "manager" {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	var c rental.TransferCreate
	fields, err := decodeTransferBody(r, &c)
	if err == nil {
		err = transferFields(fields, []string{"operation_id", "items"}, []string{"notes"})
	}
	if err == nil {
		err = postgres.ValidateTransferCreate(c)
	}
	if err != nil {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	verify := func(ctx context.Context, kind string, id uuid.UUID) error {
		return h.references.verifyReference(ctx, r.Header.Get("Authorization"), claims.TenantID, kind, id)
	}
	data, err := h.store.CreateTransfer(r.Context(), claims.TenantID, claims.UserID, c, verify)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Created(w, data)
}
func (h *TransferHandler) Command(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	var c rental.TransferCommand
	fields, err := decodeTransferBody(r, &c)
	required := []string{"operation_id", "action", "expected_revision", "reason"}
	if c.Action != "cancel" {
		required = append(required, "expected_stock_revisions")
	}
	if c.Action == "receive" || c.Action == "return_to_source" || c.Action == "resolve_loss" {
		required = append(required, "items")
	}
	if err == nil {
		err = transferFields(fields, required, nil)
	}
	if err == nil {
		err = postgres.ValidateTransferCommand(c)
	}
	if err != nil {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	if claims.Role != "admin" && claims.Role != "manager" && !(claims.Role == "user" && (c.Action == "dispatch" || c.Action == "receive" || c.Action == "return_to_source")) {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	id, err := stockEquipmentID(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	verify := func(ctx context.Context, kind string, id uuid.UUID) error {
		return h.references.verifyReference(ctx, r.Header.Get("Authorization"), claims.TenantID, kind, id)
	}
	data, err := h.store.ExecuteTransfer(r.Context(), claims.TenantID, claims.UserID, id, c, verify)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, data)
}
func transferFields(fields map[string]json.RawMessage, required, optional []string) error {
	allowed := map[string]bool{}
	for _, key := range required {
		allowed[key] = true
		if fields[key] == nil {
			return apperrors.ErrBadRequest
		}
	}
	for _, key := range optional {
		allowed[key] = true
	}
	for key, value := range fields {
		if !allowed[key] || bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return apperrors.ErrBadRequest
		}
	}
	return nil
}

// Reject duplicate keys recursively, including selectors inside item arrays.
func transferJSONValue(d *json.Decoder) error {
	token, err := d.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delim {
	case '{':
		seen := map[string]bool{}
		for d.More() {
			token, err = d.Token()
			if err != nil {
				return err
			}
			key, ok := token.(string)
			if !ok || seen[key] {
				return apperrors.ErrBadRequest
			}
			seen[key] = true
			if err = transferJSONValue(d); err != nil {
				return err
			}
		}
	case '[':
		for d.More() {
			if err = transferJSONValue(d); err != nil {
				return err
			}
		}
	default:
		return apperrors.ErrBadRequest
	}
	_, err = d.Token()
	return err
}
func decodeTransferBody(r *http.Request, target any) (map[string]json.RawMessage, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 65537))
	if err != nil || len(raw) > 65536 {
		return nil, apperrors.ErrBadRequest
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	if err = transferJSONValue(d); err != nil {
		return nil, err
	}
	r.Body = io.NopCloser(bytes.NewReader(raw))
	fields, err := decodeCountBody(r, target)
	if err != nil {
		return nil, err
	}
	var items []map[string]json.RawMessage
	if value, ok := fields["items"]; ok {
		if err = json.Unmarshal(value, &items); err != nil || items == nil {
			return nil, apperrors.ErrBadRequest
		}
		for _, item := range items {
			var required []string
			switch c := target.(type) {
			case *rental.TransferCreate:
				required = []string{"equipment_id", "from_location_id", "to_location_id", "stock_class", "quantity"}
			case *rental.TransferCommand:
				if c.Action == "resolve_loss" {
					required = []string{"line_id", "quantity"}
				} else {
					required = []string{"line_id", "quantity_available", "quantity_blocked"}
				}
			}
			if err = transferFields(item, required, nil); err != nil {
				return nil, err
			}
		}
	}
	if value, ok := fields["expected_stock_revisions"]; ok {
		var revisions []map[string]json.RawMessage
		if err = json.Unmarshal(value, &revisions); err != nil || revisions == nil {
			return nil, apperrors.ErrBadRequest
		}
		for _, revision := range revisions {
			if err = transferFields(revision, []string{"equipment_id", "expected_revision"}, nil); err != nil {
				return nil, err
			}
		}
	}
	return fields, nil
}
