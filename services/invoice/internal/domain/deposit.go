package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Arten von Kautionsbewegungen.
const (
	DepositReceived = "received" // vom Kunden erhalten
	DepositReturned = "returned" // zurückgezahlt
	DepositRetained = "retained" // endgültig einbehalten, etwa für einen Schaden
	DepositOffset   = "offset"   // mit einer Rechnung verrechnet
)

// Stand einer Kaution; er ergibt sich immer aus den Bewegungen.
const (
	DepositOpen    = "open"    // noch nichts erhalten
	DepositPartial = "partial" // erst ein Teil erhalten
	DepositHeld    = "held"    // vollständig erhalten, noch nicht abgerechnet
	DepositSettled = "settled" // nichts mehr in Verwahrung
)

// PaymentMethodDeposit kennzeichnet Zahlungen aus einer Kaution. Sie lassen sich nur dort
// zurücknehmen, damit Rechnung und Kaution zusammenpassen.
const PaymentMethodDeposit = "deposit"

// Deposit ist die Kaution zu einem Projekt. Alle Beträge sind Cent.
type Deposit struct {
	ID              uuid.UUID          `json:"id"`
	TenantID        uuid.UUID          `json:"tenant_id"`
	ProjectID       uuid.UUID          `json:"project_id"`
	ProjectName     string             `json:"project_name"`
	CustomerID      *uuid.UUID         `json:"customer_id,omitempty"`
	CustomerName    string             `json:"customer_name"`
	CustomerAddress string             `json:"-"`
	Language        string             `json:"language"`
	Amount          int64              `json:"amount"` // vereinbart
	Note            string             `json:"note"`
	CreatedBy       uuid.UUID          `json:"-"`
	CreatedAt       time.Time          `json:"created_at"`
	Received        int64              `json:"received"`
	Returned        int64              `json:"returned"`
	Retained        int64              `json:"retained"`
	Offset          int64              `json:"offset"`
	Held            int64              `json:"held"`
	Status          string             `json:"status"`
	Movements       []*DepositMovement `json:"movements"`
}

// Settle berechnet Verwahrtes und Stand aus den Summen.
func (d *Deposit) Settle() {
	d.Held = d.Received - d.Returned - d.Retained - d.Offset
	switch {
	case d.Received == 0:
		d.Status = DepositOpen
	case d.Held <= 0:
		d.Status = DepositSettled
	case d.Received < d.Amount:
		d.Status = DepositPartial
	default:
		d.Status = DepositHeld
	}
}

// DepositMovement ist eine festgeschriebene Bewegung; Gegenbuchungen sind negativ.
type DepositMovement struct {
	ID                 uuid.UUID  `json:"id"`
	TenantID           uuid.UUID  `json:"-"`
	DepositID          uuid.UUID  `json:"deposit_id"`
	Kind               string     `json:"kind"`
	Amount             int64      `json:"amount"`
	Date               string     `json:"date"`
	Method             string     `json:"method"`
	Reason             string     `json:"reason"`
	InvoiceID          *uuid.UUID `json:"invoice_id,omitempty"`
	InvoiceNumber      string     `json:"invoice_number"`
	PaymentID          *uuid.UUID `json:"-"`
	ReversesMovementID *uuid.UUID `json:"reverses_movement_id,omitempty"`
	Reversed           bool       `json:"reversed"`
	CreatedBy          uuid.UUID  `json:"-"`
	CreatedAt          time.Time  `json:"created_at"`
}

// DepositReceipt ist die aufbewahrte Quittung zu einer Bewegung.
type DepositReceipt struct {
	MovementID, TenantID uuid.UUID
	Number               string
	PDF                  []byte
}

// RetainedDeposit ist ein einbehaltener Betrag; er zählt am Tag des Einbehalts als Einnahme.
type RetainedDeposit struct {
	Date         string `json:"date"`
	Amount       int64  `json:"amount"`
	CustomerName string `json:"customer_name"`
	ProjectName  string `json:"project_name"`
	Reason       string `json:"reason"`
}

// DepositSummary zeigt, wie viel fremdes Geld verwahrt wird und was noch fehlt.
type DepositSummary struct {
	Held          int64 `json:"held"`
	HeldCount     int64 `json:"held_count"`
	Expected      int64 `json:"expected"`
	ExpectedCount int64 `json:"expected_count"`
}

// DepositFilter grenzt die Liste ein. State: "", "active" (noch nicht abgerechnet) oder ein Stand.
type DepositFilter struct {
	Page, PerPage         int
	State, Query          string
	ProjectID, CustomerID *uuid.UUID
}

type DepositRepository interface {
	Create(ctx context.Context, deposit *Deposit) error
	Get(ctx context.Context, id, tenantID uuid.UUID) (*Deposit, error)
	// Lock sperrt die Kaution bis zum Ende der Transaktion und liefert den Stand danach.
	Lock(ctx context.Context, id, tenantID uuid.UUID) (*Deposit, error)
	List(ctx context.Context, tenantID uuid.UUID, filter DepositFilter) ([]*Deposit, int64, error)
	Update(ctx context.Context, deposit *Deposit) error
	Delete(ctx context.Context, id, tenantID uuid.UUID) error
	AddMovement(ctx context.Context, movement *DepositMovement) error
	Retained(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*RetainedDeposit, error)
	Summary(ctx context.Context, tenantID uuid.UUID) (*DepositSummary, error)
	// Receipt liefert die aufbewahrte Quittung oder nil.
	Receipt(ctx context.Context, movementID, tenantID uuid.UUID) (*DepositReceipt, error)
	SaveReceipt(ctx context.Context, receipt *DepositReceipt) error
}
