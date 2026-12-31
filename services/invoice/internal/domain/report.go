package domain

import (
	"context"

	"github.com/google/uuid"
)

// CustomerRevenue fasst die Belege eines Kunden zusammen, Beträge in Cent.
// Rechnungen ohne Kundenverknüpfung stehen je Kundenname in einer eigenen Zeile.
type CustomerRevenue struct {
	CustomerID   *uuid.UUID `json:"customer_id"`
	CustomerName string     `json:"customer_name"`
	InvoicedNet  int64      `json:"invoiced_net"` // Rechnungsdatum im Zeitraum, Gutschriften und Stornos abgezogen
	Received     int64      `json:"received"`     // brutto, Zahltag im Zeitraum
	Open         int64      `json:"open"`         // brutto, heutiger Stand
}

// ProjectBilling sagt, ob ein Auftrag vollständig abgerechnet ist.
type ProjectBilling struct {
	ProjectID     uuid.UUID `json:"project_id"`
	Billed        bool      `json:"billed"`         // Rechnung oder Teilrechnungen über zusammen 100 %
	InvoicedNet   int64     `json:"invoiced_net"`   // bisher berechnet
	OpenDocuments int64     `json:"open_documents"` // noch nicht abgeschlossene Rechnungsentwürfe
}

// EquipmentRevenue ist der Netto-Umsatz der Positionen, die mit einem Gerät verknüpft sind.
type EquipmentRevenue struct {
	EquipmentID uuid.UUID `json:"equipment_id"`
	InvoicedNet int64     `json:"invoiced_net"`
}

// EquipmentRevenueReport meldet mit Linked, ob es überhaupt verknüpfte Positionen gibt.
type EquipmentRevenueReport struct {
	Linked bool                `json:"linked"`
	Rows   []*EquipmentRevenue `json:"rows"`
}

// ReportRepository liefert die Finanzdaten für Auswertungen anderer Dienste.
type ReportRepository interface {
	ByCustomer(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*CustomerRevenue, error)
	ByProject(ctx context.Context, tenantID uuid.UUID) ([]*ProjectBilling, error)
	ByEquipment(ctx context.Context, tenantID uuid.UUID, from, to string) (*EquipmentRevenueReport, error)
}
