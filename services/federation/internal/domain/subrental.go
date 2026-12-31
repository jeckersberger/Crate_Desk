package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Status of a sub-rental:
//
//	pending  -> approved | rejected | canceled
//	approved -> received | canceled
//	received -> returned
//
// rejected (partner declined), canceled (we withdrew) and returned are final.
const (
	RequestStatusPending  = "pending"
	RequestStatusApproved = "approved"
	RequestStatusReceived = "received"
	RequestStatusReturned = "returned"
	RequestStatusRejected = "rejected"
	RequestStatusCanceled = "canceled"
)

var requestTransitions = map[string][]string{
	RequestStatusPending:  {RequestStatusApproved, RequestStatusRejected, RequestStatusCanceled},
	RequestStatusApproved: {RequestStatusReceived, RequestStatusCanceled},
	RequestStatusReceived: {RequestStatusReturned},
	RequestStatusReturned: {},
	RequestStatusRejected: {},
	RequestStatusCanceled: {},
}

// ValidRequestStatus reports whether s is a known sub-rental status.
func ValidRequestStatus(s string) bool {
	_, ok := requestTransitions[s]
	return ok
}

const (
	maxQuantity    = 1_000_000
	maxTextLength  = 5000
	calendarLayout = "2006-01-02"
)

// FederationRequest is a sub-rental: equipment we rent from a partner company.
// Dates are calendar days (YYYY-MM-DD). TotalCost is in cents, nil = price open.
type FederationRequest struct {
	ID              uuid.UUID      `json:"id"`
	TenantID        uuid.UUID      `json:"tenant_id"`
	PartnerID       *uuid.UUID     `json:"partner_id"`
	PartnerName     string         `json:"partner_name"`
	ItemDescription string         `json:"item_description"`
	Quantity        int            `json:"quantity"`
	EquipmentID     *uuid.UUID     `json:"equipment_id"` // own equipment this rental adds to
	ProjectID       *uuid.UUID     `json:"project_id"`
	ProjectName     string         `json:"project_name"`
	Status          string         `json:"status"`
	StartDate       string         `json:"start_date"`
	EndDate         string         `json:"end_date"`
	TotalCost       *int64         `json:"total_cost"`
	Notes           string         `json:"notes"`
	Revision        int            `json:"revision"`
	RequestedBy     *uuid.UUID     `json:"requested_by,omitempty"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
	Events          []RequestEvent `json:"events,omitempty"`
}

// RequestEvent is one entry in the immutable status history of a sub-rental.
type RequestEvent struct {
	ID         uuid.UUID `json:"id"`
	FromStatus string    `json:"from_status"`
	ToStatus   string    `json:"to_status"`
	Note       string    `json:"note"`
	ActorID    uuid.UUID `json:"actor_id"`
	ActorName  string    `json:"actor_name"`
	CreatedAt  time.Time `json:"created_at"`
}

// Actor is the authenticated user a change is recorded for.
type Actor struct {
	ID   uuid.UUID
	Name string
}

// IsClosed reports whether no further change is possible.
func (r *FederationRequest) IsClosed() bool {
	return len(requestTransitions[r.Status]) == 0
}

// Validate checks the commercial content of a sub-rental.
func (r *FederationRequest) Validate() error {
	r.ItemDescription = strings.TrimSpace(r.ItemDescription)
	if r.ItemDescription == "" || utf8.RuneCountInString(r.ItemDescription) > 500 {
		return ErrMissingItem
	}
	if r.Quantity < 1 || r.Quantity > maxQuantity {
		return ErrInvalidQuantity
	}
	start, err := time.Parse(calendarLayout, r.StartDate)
	if err != nil {
		return ErrInvalidPeriod
	}
	end, err := time.Parse(calendarLayout, r.EndDate)
	if err != nil || end.Before(start) {
		return ErrInvalidPeriod
	}
	if r.TotalCost != nil && *r.TotalCost < 0 {
		return ErrInvalidPrice
	}
	if r.TotalCost == nil && r.Status != RequestStatusPending {
		return ErrPriceRequired
	}
	if utf8.RuneCountInString(r.Notes) > maxTextLength {
		return ErrFieldTooLong
	}
	return nil
}

// Transition moves the sub-rental to the next status and returns the history entry.
func (r *FederationRequest) Transition(to, note string, actor Actor) (*RequestEvent, error) {
	if !ValidRequestStatus(to) {
		return nil, ErrInvalidRequestStatus
	}
	note = strings.TrimSpace(note)
	if utf8.RuneCountInString(note) > maxTextLength {
		return nil, ErrFieldTooLong
	}
	allowed := false
	for _, next := range requestTransitions[r.Status] {
		allowed = allowed || next == to
	}
	if !allowed {
		return nil, ErrInvalidTransition
	}
	if to == RequestStatusApproved && r.TotalCost == nil {
		return nil, ErrPriceRequired
	}
	event := &RequestEvent{ID: uuid.New(), FromStatus: r.Status, ToStatus: to, Note: note, ActorID: actor.ID, ActorName: actor.Name}
	r.Status = to
	return event, nil
}
