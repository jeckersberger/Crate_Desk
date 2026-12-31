package application

import (
	"cmp"
	"context"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // Europe/Berlin ohne Systemdaten

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/reporting/internal/domain"
)

const maxReportYears = 10

var errPeriod = apperrors.New("INVALID_PERIOD", "Bitte einen gültigen Zeitraum von höchstens 10 Jahren wählen.", http.StatusBadRequest)

// ReportService setzt die Auswertungen aus den Daten der anderen Dienste zusammen.
type ReportService struct {
	source domain.ReportSource
	now    func() time.Time
}

func NewReportService(source domain.ReportSource) *ReportService {
	return &ReportService{source: source, now: time.Now}
}

func (s *ReportService) today() string {
	now := s.now()
	if zone, err := time.LoadLocation("Europe/Berlin"); err == nil {
		now = now.In(zone)
	}
	return now.Format(time.DateOnly)
}

func checkPeriod(from, to string) error {
	first, fromErr := time.Parse(time.DateOnly, from)
	last, toErr := time.Parse(time.DateOnly, to)
	if fromErr != nil || toErr != nil || last.Before(first) || last.After(first.AddDate(maxReportYears, 0, 0)) {
		return errPeriod
	}
	return nil
}

// together führt die Abfragen gleichzeitig aus und liefert den ersten Fehler.
func together(jobs ...func() error) error {
	errs := make(chan error, len(jobs))
	for _, job := range jobs {
		go func() { errs <- job() }()
	}
	var failed error
	for range jobs {
		if err := <-errs; err != nil && failed == nil {
			failed = err
		}
	}
	return failed
}

func into[T any](target *T, read func() (T, error)) func() error {
	return func() (err error) { *target, err = read(); return }
}

// isJob schließt Anfragen, offene Angebote und Absagen aus.
func isJob(p domain.Project) bool {
	return p.Status != "inquiry" && p.Status != "offer_sent" && p.Status != "cancelled"
}

// lastDay ist der letzte Tag; ohne Ende gilt der Beginn.
func lastDay(p domain.Project) string { return cmp.Or(p.EndDate, p.StartDate) }

// Customers wertet Umsatz und Aufträge je Kunde aus.
func (s *ReportService) Customers(ctx context.Context, authorization, from, to string) ([]domain.CustomerReportRow, error) {
	if err := checkPeriod(from, to); err != nil {
		return nil, err
	}
	var revenue []domain.CustomerRevenue
	var projects []domain.Project
	var names map[uuid.UUID]string
	if err := together(
		into(&revenue, func() ([]domain.CustomerRevenue, error) {
			return s.source.CustomerRevenue(ctx, authorization, from, to)
		}),
		into(&projects, func() ([]domain.Project, error) { return s.source.Projects(ctx, authorization) }),
		into(&names, func() (map[uuid.UUID]string, error) { return s.source.CustomerNames(ctx, authorization) }),
	); err != nil {
		return nil, err
	}
	rows, byCustomer := make([]*domain.CustomerReportRow, 0, len(revenue)), map[uuid.UUID]*domain.CustomerReportRow{}
	for _, r := range revenue {
		row := &domain.CustomerReportRow{CustomerRevenue: r}
		rows = append(rows, row)
		if r.CustomerID != nil {
			byCustomer[*r.CustomerID] = row
		}
	}
	today := s.today()
	for _, p := range projects {
		if p.CustomerID == nil || !isJob(p) || p.StartDate == "" {
			continue
		}
		inPeriod := p.StartDate <= to && lastDay(p) >= from
		row := byCustomer[*p.CustomerID]
		if row == nil {
			if !inPeriod {
				continue
			}
			row = &domain.CustomerReportRow{CustomerRevenue: domain.CustomerRevenue{CustomerID: p.CustomerID}}
			rows, byCustomer[*p.CustomerID] = append(rows, row), row
		}
		if inPeriod {
			row.Jobs++
		}
	}
	for _, p := range projects {
		if p.CustomerID == nil || !isJob(p) || p.StartDate == "" || p.StartDate > today {
			continue
		}
		if row := byCustomer[*p.CustomerID]; row != nil && p.StartDate > row.LastJobDate {
			row.LastJobID, row.LastJobName, row.LastJobDate = &p.ID, p.Name, p.StartDate
		}
	}
	result := make([]domain.CustomerReportRow, len(rows))
	for i, row := range rows {
		if row.CustomerID != nil {
			row.CustomerName = cmp.Or(names[*row.CustomerID], row.CustomerName)
		}
		result[i] = *row
	}
	slices.SortStableFunc(result, func(a, b domain.CustomerReportRow) int {
		return cmp.Or(cmp.Compare(b.InvoicedNet, a.InvoicedNet), strings.Compare(a.CustomerName, b.CustomerName))
	})
	return result, nil
}

// Equipment wertet Vermietung, Schäden und Kosten je Gerät aus.
func (s *ReportService) Equipment(ctx context.Context, authorization, from, to string) (*domain.EquipmentReport, error) {
	if err := checkPeriod(from, to); err != nil {
		return nil, err
	}
	var usage []domain.EquipmentUsage
	var revenue *domain.EquipmentRevenue
	var repairs []domain.RepairCost
	if err := together(
		into(&usage, func() ([]domain.EquipmentUsage, error) {
			return s.source.EquipmentUsage(ctx, authorization, from, to)
		}),
		into(&revenue, func() (*domain.EquipmentRevenue, error) {
			return s.source.EquipmentRevenue(ctx, authorization, from, to)
		}),
		into(&repairs, func() ([]domain.RepairCost, error) { return s.source.RepairCosts(ctx, authorization, from, to) }),
	); err != nil {
		return nil, err
	}
	invoiced, repaired := map[uuid.UUID]int64{}, map[uuid.UUID]domain.RepairCost{}
	for _, r := range revenue.Rows {
		invoiced[r.EquipmentID] = r.InvoicedNet
	}
	for _, r := range repairs {
		repaired[r.EquipmentID] = r
	}
	report := &domain.EquipmentReport{RevenueLinked: revenue.Linked, Rows: make([]domain.EquipmentReportRow, len(usage))}
	for i, u := range usage {
		row := domain.EquipmentReportRow{EquipmentUsage: u, RentalValue: u.RentalDays * u.RentalPriceDay,
			Repairs: repaired[u.EquipmentID].Repairs, RepairCost: repaired[u.EquipmentID].Cost}
		if u.PossibleDays > 0 {
			row.Utilization = math.Round(float64(u.RentalDays)*1000/float64(u.PossibleDays)) / 10
		}
		if revenue.Linked {
			net := invoiced[u.EquipmentID]
			row.Revenue = &net
		}
		report.Rows[i] = row
	}
	return report, nil
}

// Unbilled liefert beendete Aufträge ohne vollständige Rechnung, älteste zuerst.
// Beendet heißt: Status "abgeschlossen" oder der letzte Tag ist vorbei.
func (s *ReportService) Unbilled(ctx context.Context, authorization string) ([]domain.UnbilledProject, error) {
	var projects []domain.Project
	var billing []domain.ProjectBilling
	var names map[uuid.UUID]string
	if err := together(
		into(&projects, func() ([]domain.Project, error) { return s.source.Projects(ctx, authorization) }),
		into(&billing, func() ([]domain.ProjectBilling, error) { return s.source.ProjectBilling(ctx, authorization) }),
		into(&names, func() (map[uuid.UUID]string, error) { return s.source.CustomerNames(ctx, authorization) }),
	); err != nil {
		return nil, err
	}
	known := map[uuid.UUID]domain.ProjectBilling{}
	for _, b := range billing {
		known[b.ProjectID] = b
	}
	today, result := s.today(), []domain.UnbilledProject{}
	for _, p := range projects {
		finished := p.Status == "completed"
		if p.Status == "confirmed" || p.Status == "in_preparation" || p.Status == "active" {
			finished = lastDay(p) != "" && lastDay(p) < today
		}
		if !finished || known[p.ID].Billed {
			continue
		}
		row := domain.UnbilledProject{Project: p, InvoicedNet: known[p.ID].InvoicedNet, OpenDocuments: known[p.ID].OpenDocuments}
		if p.CustomerID != nil {
			row.CustomerName = names[*p.CustomerID]
		}
		result = append(result, row)
	}
	slices.SortStableFunc(result, func(a, b domain.UnbilledProject) int {
		return cmp.Or(strings.Compare(lastDay(a.Project), lastDay(b.Project)), strings.Compare(a.Name, b.Name))
	})
	return result, nil
}

// OverdueReturns liefert Material, das nach dem Mietende noch draußen ist.
// Ohne geplantes Mietende entscheidet das Projekt.
func (s *ReportService) OverdueReturns(ctx context.Context, authorization string) ([]domain.OverdueReturn, error) {
	var outstanding []domain.OutstandingRental
	var projects []domain.Project
	if err := together(
		into(&outstanding, func() ([]domain.OutstandingRental, error) { return s.source.Outstanding(ctx, authorization) }),
		into(&projects, func() ([]domain.Project, error) { return s.source.Projects(ctx, authorization) }),
	); err != nil {
		return nil, err
	}
	byID := map[uuid.UUID]domain.Project{}
	for _, p := range projects {
		byID[p.ID] = p
	}
	today, result := s.today(), []domain.OverdueReturn{}
	for _, o := range outstanding {
		p := byID[o.ProjectID]
		due, dueAt := lastDay(p), o.EndsAt
		if dueAt != nil {
			due = rental.LastDay(*dueAt).Format(time.DateOnly)
		} else {
			if dueAt = p.OccupiedUntil; dueAt == nil && due != "" {
				if day, err := time.Parse(time.DateOnly, due); err == nil {
					end := rental.DayEnd(day)
					dueAt = &end
				}
			}
			closed := slices.Contains([]string{"completed", "invoiced", "archived", "cancelled"}, p.Status)
			if !closed && (dueAt == nil || dueAt.After(s.now())) {
				continue
			}
		}
		row := domain.OverdueReturn{EquipmentID: o.EquipmentID, EquipmentName: o.EquipmentName, ProjectID: o.ProjectID, ProjectName: p.Name, ProjectNumber: p.Number,
			Quantity: o.Quantity, DueDate: due, DueAt: dueAt}
		if first, err := time.Parse(time.DateOnly, due); err == nil {
			last, _ := time.Parse(time.DateOnly, today)
			row.DaysOverdue = max(int(last.Sub(first).Hours()/24), 0)
		}
		result = append(result, row)
	}
	slices.SortStableFunc(result, func(a, b domain.OverdueReturn) int {
		return cmp.Or(cmp.Compare(b.DaysOverdue, a.DaysOverdue), strings.Compare(a.ProjectName, b.ProjectName), strings.Compare(a.EquipmentName, b.EquipmentName))
	})
	return result, nil
}
