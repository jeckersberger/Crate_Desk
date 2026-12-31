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

type CountStore interface {
	ResolveCount(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, rental.CountResolve) (*rental.CountResolution, error)
	CreateCount(context.Context, uuid.UUID, uuid.UUID, rental.CountCreate, postgres.RentalVerifier) (*rental.CountResult, error)
	ExecuteCount(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, rental.CountCommand, postgres.RentalVerifier) (*rental.CountResult, error)
	CountDetail(context.Context, uuid.UUID, uuid.UUID) (*rental.CountDetail, error)
	ListCounts(context.Context, uuid.UUID, int, int) ([]rental.CountHeader, int64, error)
}
type CountHandler struct {
	store      CountStore
	references *RentalHandler
}

func (h *CountHandler) List(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	page, perPage := 1, 20
	for key, target := range map[string]*int{"page": &page, "per_page": &perPage} {
		if raw := r.URL.Query().Get(key); raw != "" {
			v, err := strconv.Atoi(raw)
			if err != nil {
				apperrors.HandleError(w, apperrors.ErrBadRequest)
				return
			}
			*target = v
		}
	}
	data, total, err := h.store.ListCounts(r.Context(), claims.TenantID, page, perPage)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.SuccessWithMeta(w, data, response.Meta{Page: page, PerPage: perPage, Total: total})
}
func (h *CountHandler) Detail(w http.ResponseWriter, r *http.Request) {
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
	data, err := h.store.CountDetail(r.Context(), claims.TenantID, id)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, data)
}
func (h *CountHandler) Create(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	if claims.Role != "admin" && claims.Role != "manager" {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	var c rental.CountCreate
	fields, err := decodeCountBody(r, &c)
	if err == nil {
		err = validateCountCreateFields(fields)
	}
	if err == nil {
		err = postgres.ValidateCountCreate(c)
	}
	if err != nil {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	verify := func(ctx context.Context, kind string, id uuid.UUID) error {
		return h.references.verifyReference(ctx, r.Header.Get("Authorization"), claims.TenantID, kind, id)
	}
	data, err := h.store.CreateCount(r.Context(), claims.TenantID, claims.UserID, c, verify)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Created(w, data)
}
func (h *CountHandler) Command(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	var c rental.CountCommand
	fields, err := decodeCountBody(r, &c)
	if err == nil {
		err = validateCountCommandFields(fields, c.Action)
	}
	if err == nil {
		err = postgres.ValidateCountCommand(c)
	}
	if err != nil {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	if claims.Role != "admin" && claims.Role != "manager" && !(claims.Role == "user" && c.Action == "measure") {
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
	data, err := h.store.ExecuteCount(r.Context(), claims.TenantID, claims.UserID, id, c, verify)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, data)
}
func decodeCountBody(r *http.Request, target any) (map[string]json.RawMessage, error) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 65537))
	if err != nil || len(raw) > 65536 {
		return nil, apperrors.ErrBadRequest
	}
	// Reject duplicate keys, which otherwise could change which explicit selector
	// a client or intermediary believes was approved.
	dec := json.NewDecoder(bytes.NewReader(raw))
	token, err := dec.Token()
	if err != nil || token != json.Delim('{') {
		return nil, apperrors.ErrBadRequest
	}
	fields := map[string]json.RawMessage{}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return nil, err
		}
		name, ok := key.(string)
		if !ok {
			return nil, apperrors.ErrBadRequest
		}
		if _, ok := fields[name]; ok {
			return nil, apperrors.ErrBadRequest
		}
		var value json.RawMessage
		if err := dec.Decode(&value); err != nil {
			return nil, err
		}
		fields[name] = value
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return nil, apperrors.ErrBadRequest
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return nil, err
	}
	// Body operation_id is mandatory. An optional header must agree exactly.
	if header := r.Header.Get("Idempotency-Key"); header != "" {
		var body uuid.UUID
		if err := json.Unmarshal(fields["operation_id"], &body); err != nil {
			return nil, err
		}
		key, err := uuid.Parse(header)
		if err != nil || key == uuid.Nil || key != body {
			return nil, apperrors.ErrBadRequest
		}
	}
	return fields, nil
}
func validateCountCreateFields(fields map[string]json.RawMessage) error {
	for _, key := range []string{"operation_id", "location_ids"} {
		if fields[key] == nil || bytes.Equal(bytes.TrimSpace(fields[key]), []byte("null")) {
			return apperrors.ErrBadRequest
		}
	}
	for key, value := range fields {
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			return apperrors.ErrBadRequest
		}
		if key != "operation_id" && key != "location_ids" && key != "equipment_ids" && key != "notes" {
			return apperrors.ErrBadRequest
		}
	}
	return nil
}
func validateCountCommandFields(fields map[string]json.RawMessage, action string) error {
	allowed := map[string]bool{"operation_id": true, "action": true, "expected_revision": true, "reason": true}
	required := []string{"operation_id", "action", "expected_revision"}
	switch action {
	case "measure":
		for _, key := range []string{"equipment_id", "location_id", "measured_available", "measured_blocked", "notes"} {
			allowed[key] = true
		}
		required = append(required, "equipment_id", "location_id", "measured_available", "measured_blocked")
	case "include_equipment", "recount_equipment":
		allowed["equipment_id"] = true
		required = append(required, "equipment_id")
	case "complete", "cancel":
		required = append(required, "reason")
	default:
		return apperrors.ErrBadRequest
	}
	for _, key := range required {
		if fields[key] == nil {
			return apperrors.ErrBadRequest
		}
	}
	for key, value := range fields {
		if !allowed[key] || (key != "location_id" && bytes.Equal(bytes.TrimSpace(value), []byte("null"))) {
			return apperrors.ErrBadRequest
		}
	}
	return nil
}
