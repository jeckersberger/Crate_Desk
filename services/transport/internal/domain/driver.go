package domain

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

// Roles as issued by the auth service.
const (
	RoleAdmin   = "admin"
	RoleManager = "manager"
	RoleUser    = "user"
)

var (
	ErrNotOwnTour        = apperrors.Wrap(apperrors.ErrForbidden, "Diese Tour ist Ihrem Benutzerkonto nicht zugeordnet")
	ErrDriverStatus      = apperrors.Wrap(apperrors.ErrForbidden, "Stornieren und Zurücksetzen ist nur für Administratoren und Manager möglich")
	ErrDriverNotFound    = invalid("Der Fahrer wurde in der Crew nicht gefunden")
	ErrCrewUnavailable   = apperrors.New("CREW_UNAVAILABLE", "Der Fahrer konnte nicht geprüft werden. Bitte später erneut versuchen.", http.StatusServiceUnavailable)
	ErrInvalidDriverList = invalid("Der Filter driver kennt nur den Wert me")
)

// Actor is the authenticated user causing a change.
type Actor struct {
	ID    uuid.UUID
	Email string
	Role  string
}

func (a Actor) plans() bool { return a.Role == RoleAdmin || a.Role == RoleManager }

// AuthorizeWork allows planners everything and drivers only their own tour.
func (o *TransportOrder) AuthorizeWork(actor Actor) error {
	own := actor.Role == RoleUser && o.DriverUserID != nil && *o.DriverUserID == actor.ID
	if actor.plans() || own {
		return nil
	}
	return ErrNotOwnTour
}

// AuthorizeStatus additionally keeps drivers from cancelling or resetting a tour.
func (o *TransportOrder) AuthorizeStatus(actor Actor, target string) error {
	if err := o.AuthorizeWork(actor); err != nil {
		return err
	}
	if !actor.plans() && (target == StatusCancelled || target == StatusPlanned) {
		return ErrDriverStatus
	}
	return nil
}

// DriverDirectory resolves crew members at the crew service.
type DriverDirectory interface {
	// Account returns the user account linked to the crew member, or nil if there
	// is none. authorization is the caller's own credential.
	Account(ctx context.Context, authorization string, tenantID, crewMemberID uuid.UUID) (*uuid.UUID, error)
}
