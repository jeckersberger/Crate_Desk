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

type FlightcaseStore interface {
	ListFlightcases(context.Context, uuid.UUID, int, int, string, string) ([]rental.FlightcaseHeader, int64, error)
	ResolveFlightcaseBarcode(context.Context, uuid.UUID, string) (*rental.FlightcaseSnapshot, error)
	FlightcaseSnapshot(context.Context, uuid.UUID, uuid.UUID) (*rental.FlightcaseSnapshot, error)
	CreateFlightcase(context.Context, uuid.UUID, uuid.UUID, rental.FlightcaseCreate) (*rental.FlightcaseManagementResult, error)
	ExecuteFlightcase(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, rental.FlightcaseCommand) (*rental.FlightcaseManagementResult, error)
	CheckFlightcase(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, rental.FlightcaseCheck) (*rental.FlightcaseReport, error)
	FlightcaseReports(context.Context, uuid.UUID, uuid.UUID, int, int) ([]rental.FlightcaseReport, int64, error)
	FlightcaseReport(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) (*rental.FlightcaseReport, error)
	ResolveFlightcaseOperation(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, rental.FlightcaseResolve) (*rental.FlightcaseResolution, error)
}
type FlightcaseAuthorityHandler struct{ store FlightcaseStore }

func registerFlightcaseAuthority(r chi.Router, store FlightcaseStore) {
	h := &FlightcaseAuthorityHandler{store}
	r.Get("/api/v1/flightcases/catalog", h.Read)
	r.Get("/api/v1/flightcases/resolve", h.Read)
	r.Get("/api/v1/flightcases/{id}/snapshot", h.Read)
	r.Get("/api/v1/flightcases/{id}/checks", h.Read)
	r.Get("/api/v1/flightcases/{id}/checks/{reportID}", h.Read)
	r.Post("/api/v1/flightcases/create-commands", h.Write)
	r.Post("/api/v1/flightcases/{id}/commands", h.Write)
	r.Post("/api/v1/flightcases/{id}/checks", h.Write)
	r.Post("/api/v1/flightcases/operations/{operation_id}/resolve", h.Resolve)
}
func (h *FlightcaseAuthorityHandler) Read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	pattern := chi.RouteContext(r.Context()).RoutePattern()
	var data any
	var err error
	var total int64
	page, perPage, err := transferPage(r)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	switch pattern {
	case "/api/v1/flightcases/catalog":
		active := r.URL.Query().Get("active")
		if active == "" {
			active = "all"
		}
		data, total, err = h.store.ListFlightcases(r.Context(), claims.TenantID, page, perPage, r.URL.Query().Get("search"), active)
	case "/api/v1/flightcases/resolve":
		data, err = h.store.ResolveFlightcaseBarcode(r.Context(), claims.TenantID, r.URL.Query().Get("barcode"))
	default:
		var id uuid.UUID
		id, err = stockEquipmentID(r)
		if err != nil {
			break
		}
		switch pattern {
		case "/api/v1/flightcases/{id}/snapshot":
			data, err = h.store.FlightcaseSnapshot(r.Context(), claims.TenantID, id)
		case "/api/v1/flightcases/{id}/checks":
			data, total, err = h.store.FlightcaseReports(r.Context(), claims.TenantID, id, page, perPage)
		default:
			var reportID uuid.UUID
			reportID, err = parseUUID(chi.URLParam(r, "reportID"))
			if err == nil {
				data, err = h.store.FlightcaseReport(r.Context(), claims.TenantID, id, reportID)
			}
		}
	}
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if pattern == "/api/v1/flightcases/catalog" || pattern == "/api/v1/flightcases/{id}/checks" {
		response.SuccessWithMeta(w, data, response.Meta{Page: page, PerPage: perPage, Total: total})
	} else {
		response.Success(w, data)
	}
}
func caseRole(role, action string) bool {
	return role == "admin" || role == "manager" || (role == "user" && action == "check")
}
func (h *FlightcaseAuthorityHandler) Write(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	pattern := chi.RouteContext(r.Context()).RoutePattern()
	action := "create"
	if pattern == "/api/v1/flightcases/{id}/checks" {
		action = "check"
	}
	if !caseRole(claims.Role, action) {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	var result any
	var err error
	if pattern == "/api/v1/flightcases/create-commands" {
		var c rental.FlightcaseCreate
		if err = decodeFlightcaseBody(r, "create", &c); err == nil {
			result, err = h.store.CreateFlightcase(r.Context(), claims.TenantID, claims.UserID, c)
		}
	} else {
		var id uuid.UUID
		id, err = stockEquipmentID(r)
		if err == nil {
			if action == "check" {
				var c rental.FlightcaseCheck
				if err = decodeFlightcaseBody(r, "check", &c); err == nil {
					result, err = h.store.CheckFlightcase(r.Context(), claims.TenantID, claims.UserID, id, c)
				}
			} else {
				var c rental.FlightcaseCommand
				if err = decodeFlightcaseBody(r, "command", &c); err == nil {
					result, err = h.store.ExecuteFlightcase(r.Context(), claims.TenantID, claims.UserID, id, c)
				}
			}
		}
	}
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
func (h *FlightcaseAuthorityHandler) Resolve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	op, err := parseUUID(chi.URLParam(r, "operation_id"))
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	var c rental.FlightcaseResolve
	err = decodeFlightcaseBody(r, "resolve", &c)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	if !caseRole(claims.Role, c.Action) {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	result, err := h.store.ResolveFlightcaseOperation(r.Context(), claims.TenantID, claims.UserID, op, c)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}
func decodeFlightcaseBody(r *http.Request, action string, target any) error {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 524289))
	if err != nil || len(raw) > 524288 {
		return apperrors.ErrBadRequest
	}
	if err = validateFlightcaseWire(raw, action, target); err != nil {
		return apperrors.ErrBadRequest
	}
	if header := r.Header.Get("Idempotency-Key"); header != "" && action != "resolve" {
		var fields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &fields)
		var body uuid.UUID
		if json.Unmarshal(fields["operation_id"], &body) != nil || header != body.String() {
			return apperrors.ErrBadRequest
		}
	}
	return nil
}
func caseFields(fields map[string]json.RawMessage, required, optional, nullable []string) error {
	allowed := map[string]bool{}
	nulls := map[string]bool{}
	for _, k := range append(required, optional...) {
		allowed[k] = true
	}
	for _, k := range nullable {
		nulls[k] = true
	}
	for _, k := range required {
		if fields[k] == nil {
			return apperrors.ErrBadRequest
		}
	}
	for k, v := range fields {
		if !allowed[k] || (!nulls[k] && bytes.Equal(bytes.TrimSpace(v), []byte("null"))) {
			return apperrors.ErrBadRequest
		}
	}
	return nil
}
func validateFlightcaseWire(raw []byte, action string, target any) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	if err := transferJSONValue(d); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return apperrors.ErrBadRequest
	}
	d = json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(target); err != nil {
		return err
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return apperrors.ErrBadRequest
	}
	required := []string{"operation_id"}
	optional := []string{}
	nullable := []string{}
	switch action {
	case "create":
		required = append(required, "name", "barcode", "description", "items")
	case "command":
		c := target.(*rental.FlightcaseCommand)
		required = append(required, "action", "expected_revision")
		if c.Action == "replace" {
			required = append(required, "name", "barcode", "description", "items")
		}
	case "check":
		required = append(required, "expected_revision", "snapshot_sha256", "measurements", "observations", "notes")
	case "resolve":
		required = []string{"case_id", "action", "command"}
		nullable = []string{"case_id"}
	}
	if err := caseFields(fields, required, optional, nullable); err != nil {
		return err
	}
	for key, rowRequired := range map[string][]string{"items": {"equipment_id", "quantity"}, "measurements": {"equipment_id", "quantity"}, "observations": {"kind", "value", "equipment_id"}} {
		if value, ok := fields[key]; ok {
			var rows []map[string]json.RawMessage
			if json.Unmarshal(value, &rows) != nil || rows == nil {
				return apperrors.ErrBadRequest
			}
			for _, row := range rows {
				optional = nil
				nullable = nil
				if key == "measurements" {
					nullable = []string{"quantity"}
				}
				if key == "observations" {
					optional = []string{"rfid_revision"}
					nullable = []string{"equipment_id"}
				}
				if err := caseFields(row, rowRequired, optional, nullable); err != nil {
					return err
				}
			}
		}
	}
	switch c := target.(type) {
	case *rental.FlightcaseCreate:
		return postgres.ValidateFlightcaseCreate(*c)
	case *rental.FlightcaseCommand:
		return postgres.ValidateFlightcaseCommand(*c)
	case *rental.FlightcaseCheck:
		return postgres.ValidateFlightcaseCheck(*c)
	case *rental.FlightcaseResolve:
		var command any
		kind := c.Action
		switch kind {
		case "create":
			command = &rental.FlightcaseCreate{}
		case "check":
			command = &rental.FlightcaseCheck{}
		case "replace", "archive":
			kind = "command"
			command = &rental.FlightcaseCommand{}
		default:
			return apperrors.ErrBadRequest
		}
		if err := validateFlightcaseWire(c.Command, kind, command); err != nil {
			return err
		}
		_, _, err := postgres.FlightcaseResolveCommand(*c)
		return err
	}
	return nil
}
