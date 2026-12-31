package application

import (
	"context"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// CustomerReport liefert Umsatz, Zahlungen und offene Beträge je Kunde.
func (s *InvoiceService) CustomerReport(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*domain.CustomerRevenue, error) {
	if err := validatePeriod(from, to); err != nil {
		return nil, err
	}
	return s.store.Repos().Reports.ByCustomer(ctx, tenantID, from, to)
}

// ProjectReport liefert den Abrechnungsstand aller Aufträge mit Belegen.
func (s *InvoiceService) ProjectReport(ctx context.Context, tenantID uuid.UUID) ([]*domain.ProjectBilling, error) {
	return s.store.Repos().Reports.ByProject(ctx, tenantID)
}

// EquipmentReport liefert den Umsatz der mit Geräten verknüpften Positionen.
func (s *InvoiceService) EquipmentReport(ctx context.Context, tenantID uuid.UUID, from, to string) (*domain.EquipmentRevenueReport, error) {
	if err := validatePeriod(from, to); err != nil {
		return nil, err
	}
	return s.store.Repos().Reports.ByEquipment(ctx, tenantID, from, to)
}
