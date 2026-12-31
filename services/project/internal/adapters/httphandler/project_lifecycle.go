package httphandler

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/project/internal/domain"
)

type projectGate interface {
	ExecuteProject(context.Context, string, rental.ProjectCommand) (*rental.ProjectResult, error)
}

// mutateProject serializes every master write, including metadata-only PUTs, so
// stale reads cannot overwrite a terminal status committed by another request.
func (h *ProjectHandler) mutateProject(r *http.Request, id, tenant uuid.UUID, status *string, opID uuid.UUID, deleting bool, write func(context.Context) error) error {
	return h.projectService.WithProjectLock(r.Context(), id, tenant, func(ctx context.Context) error {
		current, err := h.projectService.GetByID(ctx, id, tenant)
		if err != nil {
			return err
		}
		action := ""
		if deleting {
			if err := h.projectService.RequireReservationHistoryPreserved(ctx, id, tenant); err != nil {
				return err
			}
			action = rental.CloseProject
		}
		if status != nil {
			if err := current.ValidateStatusChange(*status); err != nil {
				if err == domain.ErrInvalidProjectStatus {
					return errors.Wrap(errors.ErrBadRequest, "Der Projektstatus ist ungültig. Bitte einen anderen Status wählen.")
				}
				return errors.New("INVALID_STATUS_TRANSITION", "Dieser Statuswechsel ist für das Projekt nicht möglich. Bitte neu laden.", http.StatusConflict)
			}
			if closesProject(*status) {
				action = rental.CloseProject
			} else if closesProject(current.Status) {
				action = rental.OpenProject
			}
		}
		if action != "" {
			if action == rental.CloseProject {
				if err := h.projectService.RequireLegacyMaterialReconciled(ctx, id, tenant); err != nil {
					return err
				}
			}
			gate, ok := h.rentalCore.(projectGate)
			if !ok || gate == nil {
				return errors.New("RENTAL_UNAVAILABLE", "Die Bestandsbuchung ist gerade nicht erreichbar. Bitte später erneut versuchen.", http.StatusServiceUnavailable)
			}
			operation, err := operationID(r, opID)
			if err != nil {
				return err
			}
			result, err := gate.ExecuteProject(ctx, r.Header.Get("Authorization"), rental.ProjectCommand{OperationID: operation, ProjectID: id, Action: action})
			if err != nil {
				return err
			}
			if result == nil {
				return errors.New("RENTAL_INVALID_RESPONSE", "Die Bestandsbuchung hat keine gültige Bestätigung geliefert. Bitte später erneut versuchen.", http.StatusBadGateway)
			}
		}
		// A failed local write never compensates a committed gate command. Retrying
		// the same operation recovers acceptance and attempts the master write again.
		return write(ctx)
	})
}
