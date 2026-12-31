package domain

import (
	"testing"
)

func TestPartnerStatusConstants(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"Active", PartnerStatusActive, "active"},
		{"Inactive", PartnerStatusInactive, "inactive"},
		{"Blocked", PartnerStatusBlocked, "blocked"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Errorf("%s = %q, want %q", tt.name, tt.got, tt.want)
			}
		})
	}
}

func TestRequestStatusConstants(t *testing.T) {
	tests := []struct {
		name string
		got  string
		want string
	}{
		{"Pending", RequestStatusPending, "pending"},
		{"Approved", RequestStatusApproved, "approved"},
		{"Rejected", RequestStatusRejected, "rejected"},
		{"Canceled", RequestStatusCanceled, "canceled"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.got != tt.want {
				t.Errorf("%s = %q, want %q", tt.name, tt.got, tt.want)
			}
		})
	}
}

func openRequest(status string, cost *int64) *FederationRequest {
	return &FederationRequest{
		ItemDescription: "Traverse 3 m", Quantity: 4, Status: status,
		StartDate: "2027-03-01", EndDate: "2027-03-03", TotalCost: cost,
	}
}

func TestSubRentalTransitions(t *testing.T) {
	all := []string{RequestStatusPending, RequestStatusApproved, RequestStatusReceived, RequestStatusReturned, RequestStatusRejected, RequestStatusCanceled}
	allowed := map[string]bool{
		"pending>approved": true, "pending>rejected": true, "pending>canceled": true,
		"approved>received": true, "approved>canceled": true, "received>returned": true,
	}
	cost := int64(12000)
	for _, from := range all {
		for _, to := range all {
			request := openRequest(from, &cost)
			event, err := request.Transition(to, " Notiz ", Actor{Name: "Lager"})
			if want := allowed[from+">"+to]; (err == nil) != want {
				t.Errorf("%s -> %s: err=%v, allowed=%v", from, to, err, want)
			} else if want && (request.Status != to || event.FromStatus != from || event.ToStatus != to || event.Note != "Notiz") {
				t.Errorf("%s -> %s: request %s event %+v", from, to, request.Status, event)
			} else if !want && request.Status != from {
				t.Errorf("%s -> %s: rejected transition changed the status", from, to)
			}
		}
	}
	if _, err := openRequest(RequestStatusPending, &cost).Transition("completed", "", Actor{}); err != ErrInvalidRequestStatus {
		t.Errorf("unknown status: %v", err)
	}
	if _, err := openRequest(RequestStatusPending, nil).Transition(RequestStatusApproved, "", Actor{}); err != ErrPriceRequired {
		t.Errorf("approval without price: %v", err)
	}
	free := int64(0)
	if _, err := openRequest(RequestStatusPending, &free).Transition(RequestStatusApproved, "", Actor{}); err != nil {
		t.Errorf("free loan must be approvable: %v", err)
	}
}

func TestSubRentalValidation(t *testing.T) {
	negative := int64(-1)
	tests := map[string]struct {
		change func(*FederationRequest)
		want   error
	}{
		"valid":              {func(*FederationRequest) {}, nil},
		"same day":           {func(r *FederationRequest) { r.EndDate = r.StartDate }, nil},
		"blank item":         {func(r *FederationRequest) { r.ItemDescription = "  " }, ErrMissingItem},
		"zero quantity":      {func(r *FederationRequest) { r.Quantity = 0 }, ErrInvalidQuantity},
		"end before start":   {func(r *FederationRequest) { r.EndDate = "2027-02-28" }, ErrInvalidPeriod},
		"impossible day":     {func(r *FederationRequest) { r.StartDate = "2027-02-30" }, ErrInvalidPeriod},
		"timestamp":          {func(r *FederationRequest) { r.StartDate = "2027-03-01T00:00:00Z" }, ErrInvalidPeriod},
		"negative price":     {func(r *FederationRequest) { r.TotalCost = &negative }, ErrInvalidPrice},
		"approved, no price": {func(r *FederationRequest) { r.Status = RequestStatusApproved }, ErrPriceRequired},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			request := openRequest(RequestStatusPending, nil)
			tt.change(request)
			if err := request.Validate(); err != tt.want {
				t.Errorf("Validate() = %v, want %v", err, tt.want)
			}
		})
	}
}
