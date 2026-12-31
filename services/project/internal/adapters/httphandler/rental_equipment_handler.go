package httphandler

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/pkg/common/response"
	"github.com/jeckersberger/EquipFlow/services/project/internal/application"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

// RentalCore is the authoritative inventory command and allocation read boundary.
type RentalCore interface {
	Execute(context.Context, string, rental.Command) (*rental.Result, error)
	ListProject(context.Context, string, uuid.UUID) ([]rental.Allocation, error)
}

func (h *ProjectHandler) AddEquipment(w http.ResponseWriter, r *http.Request) {
	project, err := h.rentalProject(r)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	var req struct {
		application.AddProjectEquipmentRequest
		OperationID uuid.UUID `json:"operation_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errors.HandleError(w, errors.ErrBadRequest)
		return
	}
	opID, err := operationID(r, req.OperationID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	if req.EquipmentID == uuid.Nil || req.Quantity < 1 {
		errors.HandleError(w, errors.Wrap(errors.ErrBadRequest, "Equipment und positive Menge erforderlich"))
		return
	}
	start, end, err := allocationInterval(project, req.AllocatedFrom, req.AllocatedUntil)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	result, err := h.rentalCore.Execute(r.Context(), r.Header.Get("Authorization"), rental.Command{
		OperationID: opID, Action: rental.Allocate, ProjectID: &project.ID,
		EquipmentID: req.EquipmentID, Quantity: req.Quantity, StartsAt: start, EndsAt: end, Notes: req.Notes,
	})
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	response.Created(w, projectEquipment(result.Allocation))
}

func (h *ProjectHandler) RemoveEquipment(w http.ResponseWriter, r *http.Request) {
	project, err := h.rentalProject(r)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	assignmentID, err := parseUUID(chi.URLParam(r, "equipmentId"))
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	opID, err := operationID(r, uuid.Nil)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	allocations, err := h.rentalCore.ListProject(r.Context(), r.Header.Get("Authorization"), project.ID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	for _, allocation := range allocations {
		if allocation.ID != assignmentID || allocation.ProjectID != project.ID {
			continue
		}
		if allocation.RequirementID != nil || (allocation.SourceKind != "" && allocation.SourceKind != "manual") {
			errors.HandleError(w, errors.Wrap(errors.ErrConflict, "Diese Zuweisung muss über ihre Reservierung oder Packlistenposition geändert werden"))
			return
		}
		_, err := h.rentalCore.Execute(r.Context(), r.Header.Get("Authorization"), rental.Command{
			OperationID: opID, Action: rental.Release, ProjectID: &project.ID, EquipmentID: allocation.EquipmentID, AllocationID: &allocation.ID,
		})
		if err != nil {
			errors.HandleError(w, err)
			return
		}
		response.NoContent(w)
		return
	}
	errors.HandleError(w, errors.ErrNotFound)
}

func (h *ProjectHandler) ListEquipment(w http.ResponseWriter, r *http.Request) {
	project, err := h.rentalProject(r)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	allocations, err := h.rentalCore.ListProject(r.Context(), r.Header.Get("Authorization"), project.ID)
	if err != nil {
		errors.HandleError(w, err)
		return
	}
	items := make([]*domain.ProjectEquipment, 0, len(allocations))
	for _, allocation := range allocations {
		if allocation.ProjectID == project.ID && allocation.Status != "released" {
			items = append(items, projectEquipment(allocation))
		}
	}
	response.Success(w, items)
}

func (h *ProjectHandler) rentalProject(r *http.Request) (*domain.Project, error) {
	claims := middleware.GetClaims(r.Context())
	if claims == nil {
		return nil, errors.ErrUnauthorized
	}
	projectID, err := parseUUID(chi.URLParam(r, "id"))
	if err != nil {
		return nil, err
	}
	project, err := h.projectService.GetByID(r.Context(), projectID, claims.TenantID)
	if err != nil {
		return nil, err
	}
	if h.rentalCore == nil {
		return nil, errors.New("RENTAL_UNAVAILABLE", "Die Bestandsbuchung ist gerade nicht erreichbar. Bitte später erneut versuchen.", http.StatusServiceUnavailable)
	}
	return project, nil
}

func operationID(r *http.Request, bodyID uuid.UUID) (uuid.UUID, error) {
	if raw := r.Header.Get("Idempotency-Key"); raw != "" {
		headerID, err := uuid.Parse(raw)
		if err != nil || headerID == uuid.Nil || (bodyID != uuid.Nil && headerID != bodyID) {
			return uuid.Nil, errors.Wrap(errors.ErrBadRequest, "Ungültiger oder abweichender Idempotency-Key")
		}
		return headerID, nil
	}
	if bodyID == uuid.Nil {
		return uuid.Nil, errors.Wrap(errors.ErrBadRequest, "operation_id oder Idempotency-Key erforderlich")
	}
	return bodyID, nil
}

func allocationInterval(project *domain.Project, from, until *string) (*time.Time, *time.Time, error) {
	start, end := project.Occupancy()
	parse := func(raw *string, fallback *time.Time, finalDay bool) (*time.Time, error) {
		if raw == nil {
			return fallback, nil
		}
		if value, err := rental.ParseMoment(*raw); err == nil {
			return &value, nil
		}
		date, err := time.Parse("2006-01-02", *raw)
		if err != nil {
			return nil, errors.Wrap(errors.ErrBadRequest, "Ungültiger Zuweisungszeitraum")
		}
		// A date without a time means the whole day.
		value := rental.DayStart(date)
		if finalDay {
			value = rental.DayEnd(date)
		}
		return &value, nil
	}
	var err error
	if start, err = parse(from, start, false); err != nil {
		return nil, nil, err
	}
	if end, err = parse(until, end, true); err != nil {
		return nil, nil, err
	}
	if start == nil || end == nil || !end.After(*start) {
		return nil, nil, errors.Wrap(errors.ErrBadRequest, "Zuweisungszeitraum mit Ende nach Beginn erforderlich")
	}
	return start, end, nil
}

func projectEquipment(allocation rental.Allocation) *domain.ProjectEquipment {
	return &domain.ProjectEquipment{
		RequirementID: allocation.RequirementID, SourceKind: allocation.SourceKind,
		ID: allocation.ID, ProjectID: allocation.ProjectID, EquipmentID: allocation.EquipmentID,
		Quantity: allocation.Quantity, AllocatedFrom: allocation.StartsAt, AllocatedUntil: allocation.EndsAt,
		Status: allocation.Status, Notes: allocation.Notes, CheckedOut: allocation.CheckedOut,
		Returned: allocation.Returned, ReturnedDamaged: allocation.ReturnedDamaged, Outstanding: allocation.Outstanding,
		Consumed: allocation.Consumed,
	}
}

func closesProject(status string) bool {
	return status == domain.ProjectStatusCompleted || status == domain.ProjectStatusCancelled ||
		status == domain.ProjectStatusArchived || status == domain.ProjectStatusInvoiced
}
