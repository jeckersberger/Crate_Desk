package clients

import (
	"context"
	"fmt"
	"net/url"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/reporting/internal/domain"
)

const (
	customersPerPage = 100
	maxCustomerPages = 500
)

func period(from, to string) string { return "?" + url.Values{"from": {from}, "to": {to}}.Encode() }

func load[T any](ctx context.Context, m *Metrics, authorization, address string) (T, error) {
	var target T
	_, err := m.get(ctx, authorization, address, &target)
	return target, err
}

func (m *Metrics) CustomerRevenue(ctx context.Context, authorization, from, to string) ([]domain.CustomerRevenue, error) {
	return load[[]domain.CustomerRevenue](ctx, m, authorization, m.urls.Invoice+"/api/v1/invoices/report/customers"+period(from, to))
}

func (m *Metrics) ProjectBilling(ctx context.Context, authorization string) ([]domain.ProjectBilling, error) {
	return load[[]domain.ProjectBilling](ctx, m, authorization, m.urls.Invoice+"/api/v1/invoices/report/projects")
}

func (m *Metrics) EquipmentRevenue(ctx context.Context, authorization, from, to string) (*domain.EquipmentRevenue, error) {
	revenue, err := load[domain.EquipmentRevenue](ctx, m, authorization, m.urls.Invoice+"/api/v1/invoices/report/equipment"+period(from, to))
	return &revenue, err
}

func (m *Metrics) Projects(ctx context.Context, authorization string) ([]domain.Project, error) {
	return load[[]domain.Project](ctx, m, authorization, m.urls.Project+"/api/v1/projects/overview")
}

func (m *Metrics) EquipmentUsage(ctx context.Context, authorization, from, to string) ([]domain.EquipmentUsage, error) {
	return load[[]domain.EquipmentUsage](ctx, m, authorization, m.urls.Inventory+"/api/v1/rental/report/equipment"+period(from, to))
}

func (m *Metrics) Outstanding(ctx context.Context, authorization string) ([]domain.OutstandingRental, error) {
	return load[[]domain.OutstandingRental](ctx, m, authorization, m.urls.Inventory+"/api/v1/rental/report/outstanding")
}

func (m *Metrics) RepairCosts(ctx context.Context, authorization, from, to string) ([]domain.RepairCost, error) {
	return load[[]domain.RepairCost](ctx, m, authorization, m.urls.Maintenance+"/api/v1/maintenance-tasks/report"+period(from, to))
}

// CustomerNames liest alle Seiten der Kundenliste, auch archivierte Kunden.
func (m *Metrics) CustomerNames(ctx context.Context, authorization string) (map[uuid.UUID]string, error) {
	type customer struct {
		ID   uuid.UUID `json:"id"`
		Name string    `json:"company_name"`
	}
	names := map[uuid.UUID]string{}
	for _, archived := range []bool{false, true} {
		for page := 1; ; page++ {
			if page > maxCustomerPages {
				return nil, errSource
			}
			customers, err := load[[]customer](ctx, m, authorization, fmt.Sprintf("%s/api/v1/customers?page=%d&per_page=%d&archived=%t", m.urls.Customer, page, customersPerPage, archived))
			if err != nil {
				return nil, err
			}
			for _, c := range customers {
				names[c.ID] = c.Name
			}
			if len(customers) < customersPerPage {
				break
			}
		}
	}
	return names, nil
}

var _ domain.ReportSource = (*Metrics)(nil)
