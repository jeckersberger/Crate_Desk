package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Quelldaten der anderen Dienste. Beträge sind immer Cent.
type (
	CustomerRevenue struct {
		CustomerID   *uuid.UUID `json:"customer_id"`
		CustomerName string     `json:"customer_name"`
		InvoicedNet  int64      `json:"invoiced_net"`
		Received     int64      `json:"received"`
		Open         int64      `json:"open"`
	}
	ProjectBilling struct {
		ProjectID     uuid.UUID `json:"project_id"`
		Billed        bool      `json:"billed"`
		InvoicedNet   int64     `json:"invoiced_net"`
		OpenDocuments int64     `json:"open_documents"`
	}
	EquipmentRevenue struct {
		Linked bool `json:"linked"`
		Rows   []struct {
			EquipmentID uuid.UUID `json:"equipment_id"`
			InvoicedNet int64     `json:"invoiced_net"`
		} `json:"rows"`
	}
	Project struct {
		ID         uuid.UUID  `json:"id"`
		Name       string     `json:"name"`
		Number     string     `json:"project_number"`
		Status     string     `json:"status"`
		CustomerID *uuid.UUID `json:"customer_id"`
		StartDate  string     `json:"start_date"`
		EndDate    string     `json:"end_date"`
		// OccupiedUntil ist das genaue Ende samt Abbau, ausschließlich.
		OccupiedUntil *time.Time `json:"occupied_until,omitempty"`
	}
	EquipmentUsage struct {
		EquipmentID    uuid.UUID `json:"equipment_id"`
		Name           string    `json:"name"`
		LoanPartner    string    `json:"loan_partner,omitempty"` // Eigentümer eines Leihgeräts
		IsActive       bool      `json:"is_active"`
		QuantityTotal  int64     `json:"quantity_total"`
		RentalPriceDay int64     `json:"rental_price_day"`
		PurchasePrice  int64     `json:"purchase_price"`
		RentalDays     int64     `json:"rental_days"`
		PossibleDays   int64     `json:"possible_days"`
		Projects       int64     `json:"projects"`
		Damaged        int64     `json:"damaged"`
	}
	RepairCost struct {
		EquipmentID uuid.UUID `json:"equipment_id"`
		Repairs     int64     `json:"repairs"`
		Cost        int64     `json:"cost"`
	}
	OutstandingRental struct {
		EquipmentID   uuid.UUID  `json:"equipment_id"`
		EquipmentName string     `json:"equipment_name"`
		ProjectID     uuid.UUID  `json:"project_id"`
		Quantity      int64      `json:"quantity"`
		EndsAt        *time.Time `json:"ends_at"`
	}
)

// ReportSource liest mit dem Token des Benutzers. Fehlt eine Quelle, ist das ein
// Fehler: Unvollständige Zahlen wären schlimmer als keine.
type ReportSource interface {
	CustomerRevenue(ctx context.Context, authorization, from, to string) ([]CustomerRevenue, error)
	CustomerNames(ctx context.Context, authorization string) (map[uuid.UUID]string, error)
	ProjectBilling(ctx context.Context, authorization string) ([]ProjectBilling, error)
	EquipmentRevenue(ctx context.Context, authorization, from, to string) (*EquipmentRevenue, error)
	Projects(ctx context.Context, authorization string) ([]Project, error)
	EquipmentUsage(ctx context.Context, authorization, from, to string) ([]EquipmentUsage, error)
	Outstanding(ctx context.Context, authorization string) ([]OutstandingRental, error)
	RepairCosts(ctx context.Context, authorization, from, to string) ([]RepairCost, error)
}

// CustomerReportRow ist eine Zeile der Auswertung je Kunde.
type CustomerReportRow struct {
	CustomerRevenue
	Jobs        int64      `json:"jobs"` // Aufträge im Zeitraum
	LastJobID   *uuid.UUID `json:"last_job_id"`
	LastJobName string     `json:"last_job_name"`
	LastJobDate string     `json:"last_job_date"`
}

// EquipmentReportRow ist eine Zeile der Auswertung je Gerät.
type EquipmentReportRow struct {
	EquipmentUsage
	Utilization float64 `json:"utilization"` // Prozent, eine Nachkommastelle
	// RentalValue ist der rechnerische Mietwert: Miettage mal Listen-Tagespreis,
	// ohne Staffel und Rabatt. Er ist kein Umsatz.
	RentalValue int64  `json:"rental_value"`
	Revenue     *int64 `json:"revenue"` // nur mit verknüpften Rechnungspositionen
	Repairs     int64  `json:"repairs"`
	RepairCost  int64  `json:"repair_cost"`
}

type EquipmentReport struct {
	RevenueLinked bool                 `json:"revenue_linked"`
	Rows          []EquipmentReportRow `json:"rows"`
}

// UnbilledProject ist ein beendeter Auftrag ohne vollständige Rechnung.
type UnbilledProject struct {
	Project
	CustomerName  string `json:"customer_name"`
	InvoicedNet   int64  `json:"invoiced_net"`
	OpenDocuments int64  `json:"open_documents"`
}

// OverdueReturn ist ausgegebenes Material nach dem geplanten Mietende.
type OverdueReturn struct {
	EquipmentID   uuid.UUID `json:"equipment_id"`
	EquipmentName string    `json:"equipment_name"`
	ProjectID     uuid.UUID `json:"project_id"`
	ProjectName   string    `json:"project_name"`
	ProjectNumber string    `json:"project_number"`
	Quantity      int64     `json:"quantity"`
	DueDate       string    `json:"due_date"` // letzter Miettag, leer wenn unbekannt
	// DueAt ist der Zeitpunkt, ab dem das Material fehlt; ganztägig das Tagesende.
	DueAt       *time.Time `json:"due_at"`
	DaysOverdue int        `json:"days_overdue"`
}
