package domain

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// EquipmentStatuses und ProjectStatuses sind die Status der jeweiligen Dienste.
var (
	EquipmentStatuses = []string{"available", "reserved", "checked_out", "in_transit", "in_maintenance", "damaged", "retired"}
	ProjectStatuses   = []string{"inquiry", "offer_sent", "confirmed", "in_preparation", "active", "completed", "invoiced", "archived", "cancelled"}
)

// Metrics sind die Rohwerte aus den anderen Diensten, Beträge in Cent.
type Metrics struct {
	EquipmentStatus map[string]int
	ProjectStatus   map[string]int
	CustomerCount   int
	Invoices        struct {
		InvoicedNet   int64 `json:"invoiced_net"`
		OpenAmount    int64 `json:"open_amount"`
		OverdueAmount int64 `json:"overdue_amount"`
	}
}

// MetricsSource liest die Rohwerte für eine Firma.
type MetricsSource interface {
	Collect(ctx context.Context, authorization, from, to string) (*Metrics, error)
}

// NewKPISnapshot berechnet die Kennzahlen eines Tages. Ausgemusterte Geräte
// zählen nicht zum Bestand; als unterwegs gelten ausgegebene Geräte und Geräte im Transport.
func NewKPISnapshot(tenantID uuid.UUID, now time.Time, m *Metrics) *KPISnapshot {
	snapshot := &KPISnapshot{
		ID: uuid.New(), TenantID: tenantID, SnapshotDate: now.Format("2006-01-02"),
		ActiveProjects:     m.ProjectStatus["confirmed"] + m.ProjectStatus["in_preparation"] + m.ProjectStatus["active"],
		EquipmentOutCount:  m.EquipmentStatus["checked_out"] + m.EquipmentStatus["in_transit"],
		OpenInvoicesAmount: m.Invoices.OpenAmount, OverdueInvoicesAmount: m.Invoices.OverdueAmount,
		MonthlyRevenue: m.Invoices.InvoicedNet, CustomerCount: m.CustomerCount,
		EquipmentStatus: m.EquipmentStatus, ProjectStatus: m.ProjectStatus,
	}
	for status, count := range m.EquipmentStatus {
		if status != "retired" {
			snapshot.TotalEquipment += count
		}
	}
	if snapshot.TotalEquipment > 0 {
		snapshot.UtilizationPct = (snapshot.EquipmentOutCount*200 + snapshot.TotalEquipment) / (2 * snapshot.TotalEquipment)
	}
	return snapshot
}
