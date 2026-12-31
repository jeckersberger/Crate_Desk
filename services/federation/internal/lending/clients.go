package lending

import (
	"context"
	stderrors "errors"
	"net/url"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	common "github.com/jeckersberger/EquipFlow/pkg/common/peer"
)

// Services are the other services of the own installation.
type Services struct {
	Inventory, Project, Invoice, Customer, Auth, Crew *common.Client
}

// ServicesFromEnv finds the services. credential opens their internal endpoints.
func ServicesFromEnv(credential string) Services {
	return Services{
		Inventory: common.FromEnv("INVENTORY_BASE_URL", "http://cratedesk-inventory:8002", "Die Lagerverwaltung").WithCredential(credential),
		// Booking the material of a large loan takes longer than the usual limit.
		Project:  common.FromEnv("PROJECT_BASE_URL", "http://cratedesk-project:8003", "Die Projektverwaltung").WithTimeout(time.Minute),
		Invoice:  common.FromEnv("INVOICE_BASE_URL", "http://cratedesk-invoice:8006", "Die Rechnungsverwaltung"),
		Customer: common.FromEnv("CUSTOMER_BASE_URL", "http://cratedesk-customer:8019", "Die Kundenverwaltung"),
		Crew:     common.FromEnv("CREW_BASE_URL", "http://cratedesk-crew:8008", "Die Crew-Verwaltung"),
		Auth:     common.FromEnv("AUTH_BASE_URL", "http://auth:8001", "Die Anmeldung").WithCredential(credential),
	}
}

type offerLine struct {
	Ref
	Quantity int `json:"quantity"`
}

type offerRequest struct {
	TenantID uuid.UUID   `json:"tenant_id"`
	Shares   []shareRule `json:"shares"`
	Start    string      `json:"start_date"`
	End      string      `json:"end_date"`
	Search   string      `json:"search,omitempty"`
	Quantity int         `json:"quantity,omitempty"`
	Page     int         `json:"page,omitempty"`
	PerPage  int         `json:"per_page,omitempty"`
	Lines    []offerLine `json:"lines,omitempty"`
}

type shareRule struct {
	Kind     string    `json:"kind"`
	RefID    uuid.UUID `json:"ref_id"`
	Excluded bool      `json:"excluded"`
}

type content struct {
	Name     string `json:"name"`
	Unit     string `json:"unit"`
	Quantity int    `json:"quantity"`
}

type offered struct {
	Ref
	Found       bool      `json:"found"`
	Name        string    `json:"name"`
	Unit        string    `json:"unit"`
	Quantity    int       `json:"quantity"`
	Available   int       `json:"available"`
	Priced      bool      `json:"priced"`
	TotalNet    int64     `json:"total_net"`
	Included    []content `json:"included"`
	Missing     []content `json:"missing"`
	Allocations []struct {
		EquipmentID uuid.UUID `json:"equipment_id"`
		Name        string    `json:"name"`
		Quantity    int       `json:"quantity"`
	} `json:"allocations"`
}

func (o offered) pieces() int {
	pieces := 0
	if o.Kind != "set" {
		pieces = 1
	}
	for _, part := range o.Included {
		pieces += part.Quantity
	}
	return pieces
}

type offer struct {
	Days  int       `json:"days"`
	Lines []offered `json:"lines"`
	Total int64     `json:"total"`
}

func (s Services) offer(ctx context.Context, req offerRequest, from, until time.Time) (*offer, error) {
	req.Start, req.End = from.UTC().Format(time.RFC3339), until.UTC().Format(time.RFC3339)
	answer := &offer{}
	if err := s.Inventory.Post(ctx, "/internal/v1/loans/offer", "", req, answer); err != nil {
		return nil, err
	}
	if len(req.Lines) > 0 && len(answer.Lines) != len(req.Lines) {
		return nil, errors.ErrInternal
	}
	return answer, nil
}

// lentDevice is a device in the project of a loan, as the own stock knows it.
type lentDevice struct {
	EquipmentID uuid.UUID  `json:"equipment_id"`
	TypeID      *uuid.UUID `json:"type_id"`
	Name        string     `json:"name"`
	Unit        string     `json:"unit"`
	Barcode     string     `json:"barcode"`
	RFID        string     `json:"rfid_tag"`
	Serial      string     `json:"serial_number"`
	Quantity    int        `json:"quantity"`
	CheckedOut  int        `json:"checked_out"`
	Returned    int        `json:"returned"`
	Damaged     int        `json:"damaged"`
}

func (s Services) lent(ctx context.Context, tenant, project uuid.UUID) ([]lentDevice, error) {
	devices := []lentDevice{}
	_, err := s.Inventory.Get(ctx, "/internal/v1/loans/lent?"+url.Values{"tenant_id": {tenant.String()}, "project_id": {project.String()}}.Encode(), "", &devices)
	return devices, err
}

type syncDevice struct {
	SourceID uuid.UUID `json:"source_id"`
	Name     string    `json:"name"`
	Unit     string    `json:"unit"`
	Quantity int       `json:"quantity"`
	Barcode  string    `json:"barcode"`
	RFID     string    `json:"rfid_tag"`
	Serial   string    `json:"serial_number"`
	Back     bool      `json:"back"`
}

type syncRequest struct {
	TenantID  uuid.UUID    `json:"tenant_id"`
	ActorID   uuid.UUID    `json:"actor_id"`
	LoanID    uuid.UUID    `json:"loan_id"`
	Partner   string       `json:"partner"`
	ProjectID uuid.UUID    `json:"project_id"`
	From      time.Time    `json:"from"`
	Until     time.Time    `json:"until"`
	Devices   []syncDevice `json:"devices"`
}

type syncedDevice struct {
	Name        string `json:"name"`
	Active      bool   `json:"active"`
	Outstanding int    `json:"outstanding"`
	Note        string `json:"note"`
}

func (s Services) sync(ctx context.Context, req syncRequest) ([]syncedDevice, error) {
	devices := []syncedDevice{}
	return devices, s.Inventory.Post(ctx, "/internal/v1/loans/sync", "", req, &devices)
}

// modules remembers for a short time whether companies use the partner module.
type modules struct {
	auth  *common.Client
	mu    sync.Mutex
	known map[uuid.UUID]moduleState
}

type moduleState struct {
	on    bool
	until time.Time
}

const moduleMemory = 15 * time.Second

func (m *modules) on(ctx context.Context, tenant uuid.UUID) (bool, error) {
	m.mu.Lock()
	state, ok := m.known[tenant]
	m.mu.Unlock()
	if ok && time.Now().Before(state.until) {
		return state.on, nil
	}
	var answer struct {
		Modules *[]string `json:"modules"` // null: never chosen, everything is on
	}
	if _, err := m.auth.Get(ctx, "/internal/v1/companies/"+tenant.String()+"/modules", "", &answer); err != nil {
		return false, err
	}
	state = moduleState{on: answer.Modules == nil, until: time.Now().Add(moduleMemory)}
	if answer.Modules != nil {
		for _, name := range *answer.Modules {
			state.on = state.on || name == "federation"
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.known[tenant] = state
	return state.on, nil
}

func isStatus(err error, status int) bool {
	var known *errors.AppError
	return stderrors.As(err, &known) && known.HTTPStatus == status
}
