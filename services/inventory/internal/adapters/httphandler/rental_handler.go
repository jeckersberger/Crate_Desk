package httphandler

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/inventory/internal/infrastructure/postgres"
)

type RentalStore interface {
	ExecutePackingLifecycle(context.Context, uuid.UUID, uuid.UUID, rental.PackingLifecycleCommand, postgres.RentalVerifier, postgres.PackingLifecycleVerifier) (*rental.PackingLifecycleResult, error)
	ExecutePacking(context.Context, uuid.UUID, uuid.UUID, rental.PackingCommand, postgres.RentalVerifier, postgres.PackingVerifier) (*rental.PackingResult, error)
	ListPacking(context.Context, uuid.UUID, *uuid.UUID, *uuid.UUID) ([]rental.PackingLine, error)
	Execute(context.Context, uuid.UUID, uuid.UUID, rental.Command, postgres.RentalVerifier) (*rental.Result, error)
	ExecuteProject(context.Context, uuid.UUID, uuid.UUID, rental.ProjectCommand, postgres.RentalVerifier) (*rental.ProjectResult, error)
	ExecuteRequirement(context.Context, uuid.UUID, uuid.UUID, rental.RequirementCommand, postgres.RentalVerifier) (*rental.RequirementResult, error)
	ListRequirements(context.Context, uuid.UUID, *uuid.UUID, *uuid.UUID) ([]rental.Requirement, error)
	List(context.Context, uuid.UUID, uuid.UUID, bool) ([]rental.Allocation, error)
	ExecutePeriod(context.Context, uuid.UUID, uuid.UUID, rental.PeriodCommand, postgres.RentalVerifier) (*rental.PeriodResult, error)
	LateReturns(context.Context, uuid.UUID, uuid.UUID) ([]rental.LateReturn, error)
}
type RentalHandler struct {
	store                    RentalStore
	projectURL, warehouseURL string
	client                   *http.Client
}

func NewRentalHandler(store RentalStore, projectURL, warehouseURL string) *RentalHandler {
	return &RentalHandler{store: store, projectURL: strings.TrimRight(projectURL, "/"), warehouseURL: strings.TrimRight(warehouseURL, "/"), client: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (h *RentalHandler) Command(w http.ResponseWriter, r *http.Request) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	var command rental.Command
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&command); err != nil {
		apperrors.HandleError(w, apperrors.Wrap(apperrors.ErrBadRequest, "Die Buchung enthält ungültige Angaben. Bitte neu laden und erneut versuchen."))
		return
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	permitted := claims.Role == "admin" || claims.Role == "manager"
	if command.Action == rental.Checkout || command.Action == rental.Checkin {
		permitted = permitted || claims.Role == "user"
	}
	if claims.Role == "user" && command.Action == rental.Allocate {
		if err := h.onlyAdds(r.Context(), claims.TenantID, command); err != nil {
			apperrors.HandleError(w, err)
			return
		}
		permitted = true
	}
	if !permitted {
		apperrors.HandleError(w, apperrors.ErrForbidden)
		return
	}
	verify := func(ctx context.Context, kind string, id uuid.UUID) error {
		return h.verifyReference(ctx, r.Header.Get("Authorization"), claims.TenantID, kind, id)
	}
	result, err := h.store.Execute(r.Context(), claims.TenantID, claims.UserID, command, verify)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}

// onlyAdds lets warehouse staff take a device along that nobody planned. An
// assignment replaces the previous one, so without this check the same command
// could also reduce what the office planned or move it to other times.
func (h *RentalHandler) onlyAdds(ctx context.Context, tenant uuid.UUID, command rental.Command) error {
	if command.ProjectID == nil {
		return apperrors.ErrForbidden
	}
	allocations, err := h.store.List(ctx, tenant, *command.ProjectID, true)
	if err != nil {
		return err
	}
	for _, planned := range allocations {
		if planned.EquipmentID != command.EquipmentID || planned.RequirementID != nil || planned.Status == "released" {
			continue
		}
		if command.Quantity < planned.Quantity || !sameTime(command.StartsAt, planned.StartsAt) || !sameTime(command.EndsAt, planned.EndsAt) {
			return apperrors.Wrap(apperrors.ErrForbidden, "Ihr Konto darf Geräte zum Projekt hinzufügen, aber die Planung nicht verringern oder verschieben.")
		}
	}
	return nil
}

func sameTime(a, b *time.Time) bool {
	return a == nil && b == nil || a != nil && b != nil && a.Equal(*b)
}

func (h *RentalHandler) ProjectEquipment(w http.ResponseWriter, r *http.Request) { h.list(w, r, true) }

// EquipmentAllocations exposes only physical outstanding allocations for checkin selection.
func (h *RentalHandler) EquipmentAllocations(w http.ResponseWriter, r *http.Request) {
	h.list(w, r, false)
}
func (h *RentalHandler) list(w http.ResponseWriter, r *http.Request, project bool) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		apperrors.HandleError(w, apperrors.ErrUnauthorized)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil || id == uuid.Nil {
		apperrors.HandleError(w, apperrors.ErrBadRequest)
		return
	}
	result, err := h.store.List(r.Context(), claims.TenantID, id, project)
	if err != nil {
		apperrors.HandleError(w, err)
		return
	}
	response.Success(w, result)
}

func (h *RentalHandler) verifyReference(ctx context.Context, authorization string, tenant uuid.UUID, kind string, id uuid.UUID) error {
	base, path := h.projectURL, "/api/v1/projects/"
	if kind == "location" || kind == "location_source" {
		base, path = h.warehouseURL, "/api/v1/locations/"
	}
	if base == "" {
		return apperrors.New("REFERENCE_UNAVAILABLE", "Die Projekt- oder Lagerverwaltung ist gerade nicht erreichbar. Bitte später erneut versuchen.", http.StatusServiceUnavailable)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+path+id.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", authorization)
	res, err := h.client.Do(req)
	if err != nil {
		return apperrors.New("REFERENCE_UNAVAILABLE", "Die Projekt- oder Lagerverwaltung ist gerade nicht erreichbar. Bitte später erneut versuchen.", http.StatusServiceUnavailable)
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return apperrors.ErrNotFound
	}
	if res.StatusCode == http.StatusForbidden || res.StatusCode == http.StatusUnauthorized {
		return apperrors.ErrForbidden
	}
	if res.StatusCode != http.StatusOK {
		return apperrors.New("REFERENCE_UNAVAILABLE", "Die Projekt- oder Lagerverwaltung ist gerade nicht erreichbar. Bitte später erneut versuchen.", http.StatusServiceUnavailable)
	}
	var envelope struct {
		Data struct {
			ID       uuid.UUID `json:"id"`
			TenantID uuid.UUID `json:"tenant_id"`
			Status   string    `json:"status"`
			IsActive *bool     `json:"is_active"`
		}
	}
	if err := json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&envelope); err != nil {
		return apperrors.ErrInternal
	}
	if envelope.Data.ID != id || envelope.Data.TenantID != tenant {
		return apperrors.ErrNotFound
	}
	if kind == "location" && (envelope.Data.IsActive == nil || !*envelope.Data.IsActive) {
		return apperrors.Wrap(apperrors.ErrConflict, "Der Ziel-Lagerplatz ist nicht aktiv. Bitte einen anderen Lagerplatz wählen.")
	}
	terminal := envelope.Data.Status == "completed" || envelope.Data.Status == "cancelled" || envelope.Data.Status == "archived" || envelope.Data.Status == "invoiced"
	if kind == "project" && terminal {
		return apperrors.Wrap(apperrors.ErrConflict, "Das Projekt ist abgeschlossen. Bitte zuerst das Projekt wieder öffnen.")
	}
	if kind == "project_closed" && !terminal {
		return apperrors.Wrap(apperrors.ErrConflict, "Das Projekt wurde zwischenzeitlich geändert. Bitte neu laden.")
	}
	return nil
}
