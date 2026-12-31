package httphandler

import (
	"net/http"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/middleware"
	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

// parseUUID parses a string into a uuid.UUID, returning an AppError on failure.
func parseUUID(raw string) (uuid.UUID, error) {
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, errors.Wrap(errors.ErrBadRequest, "Die Kennung ist ungültig.")
	}
	return id, nil
}

// managesCrew reports whether the caller may see and edit personnel data.
func managesCrew(claims *middleware.Claims) bool {
	return claims.Role == "admin" || claims.Role == "manager"
}

// visibleMember hides wage and internal notes from everyone who does not manage the crew.
func visibleMember(claims *middleware.Claims, member *domain.CrewMember) *domain.CrewMember {
	if managesCrew(claims) || member == nil {
		return member
	}
	visible := *member
	visible.HourlyRate, visible.Notes = 0, ""
	return &visible
}

// visibleBlocks hides the reason of an absence, for example an illness.
func visibleBlocks(claims *middleware.Claims, blocks []*domain.AvailabilityBlock) []*domain.AvailabilityBlock {
	if managesCrew(claims) {
		return blocks
	}
	visible := make([]*domain.AvailabilityBlock, 0, len(blocks))
	for _, block := range blocks {
		copied := *block
		copied.BlockType, copied.Notes = domain.BlockTypeBlocked, ""
		visible = append(visible, &copied)
	}
	return visible
}

// visibleAvailability hides the notes on single days.
func visibleAvailability(claims *middleware.Claims, entries []*domain.CrewAvailability) []*domain.CrewAvailability {
	if managesCrew(claims) {
		return entries
	}
	visible := make([]*domain.CrewAvailability, 0, len(entries))
	for _, entry := range entries {
		copied := *entry
		copied.Note = ""
		visible = append(visible, &copied)
	}
	return visible
}

// actorOf names the signed-in user for logs and permission checks.
func actorOf(claims *middleware.Claims) domain.Actor {
	return domain.Actor{ID: claims.UserID, Email: claims.Email, Role: claims.Role}
}

func optionalUUID(raw string) (*uuid.UUID, error) {
	if raw == "" {
		return nil, nil
	}
	id, err := parseUUID(raw)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// decodeStrict refuses unknown fields, so a misspelled field never gets lost silently.
func decodeStrict(r *http.Request, target any) error {
	if err := decodeBookingJSON(r, target); err != nil {
		return errors.Wrap(errors.ErrBadRequest, "Die Anfrage ist ungültig.")
	}
	return nil
}
