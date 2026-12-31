package application

import (
	"context"
	"strings"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// ShopSetup is the settings page: the settings and what keeps the shop from opening.
type ShopSetup struct {
	domain.ShopSettings
	Obstacle string `json:"obstacle"`
}

func (s *ShopService) Setup(ctx context.Context, tenant uuid.UUID) (*ShopSetup, error) {
	settings, err := s.repo.Settings(ctx, tenant)
	if err != nil {
		return nil, err
	}
	setup := &ShopSetup{ShopSettings: *settings}
	if err := s.canOpen(ctx, tenant); err != nil {
		app, ok := err.(*apperrors.AppError)
		if !ok {
			return nil, err
		}
		setup.Obstacle = app.Message
	}
	return setup, nil
}

// canOpen checks what a public shop needs: a company that is the only one here
// and an imprint and privacy notice that can be shown.
func (s *ShopService) canOpen(ctx context.Context, tenant uuid.UUID) error {
	if s.catalog == nil {
		return apperrors.New("SHOP_NOT_READY", "Der Webshop kann noch nicht eingeschaltet werden: Auf dem Server fehlt der gemeinsame Dienstschlüssel (NOTIFICATION_SERVICE_CREDENTIAL). Bitte die Installation aktualisieren.", 409)
	}
	company, err := s.catalog.Company(ctx)
	if apperrors.Is(err, apperrors.ErrNotFound) || err == nil && company.TenantID != tenant {
		return apperrors.New("SHOP_NOT_READY", "Der Webshop gehört immer zu genau einer Firma. In dieser Installation sind mehrere Firmen eingerichtet; für den Shop braucht die Firma eine eigene Installation.", 409)
	}
	if err != nil {
		return err
	}
	if missing := company.MissingDetails(); len(missing) > 0 {
		return apperrors.New("SHOP_NOT_READY", "Impressum und Datenschutzerklärung sind noch nicht vollständig. Bitte zuerst in den Firmeneinstellungen ergänzen: "+strings.Join(missing, ", ")+".", 409)
	}
	return nil
}

func (s *ShopService) SaveSetup(ctx context.Context, tenant, actor uuid.UUID, settings domain.ShopSettings) (*ShopSetup, error) {
	settings.TenantID = tenant
	if err := settings.Normalize(); err != nil {
		return nil, err
	}
	if settings.Enabled {
		if err := s.canOpen(ctx, tenant); err != nil {
			return nil, err
		}
	}
	if err := s.repo.SaveSettings(ctx, actor, &settings); err != nil {
		return nil, err
	}
	s.logger.Info().Bool("enabled", settings.Enabled).Msg("shop settings saved")
	return s.Setup(ctx, tenant)
}

func (s *ShopService) Orders(ctx context.Context, tenant uuid.UUID, filter domain.ShopOrderFilter) ([]domain.ShopOrder, int64, error) {
	if err := filter.Normalize(); err != nil {
		return nil, 0, err
	}
	return s.repo.List(ctx, tenant, filter)
}

// ShopStockLine tells for one position how much is free right now.
type ShopStockLine struct {
	Quantity  int                  `json:"quantity"`
	Available int                  `json:"available"`
	Missing   []domain.ShopContent `json:"missing"`
	// Gone: archived or deleted since the order was placed.
	Gone bool `json:"gone"`
}

type ShopOrderDetail struct {
	*domain.ShopOrder
	// Stock belongs to Items; empty when it could not be read or no longer matters.
	Stock      []ShopStockLine  `json:"stock"`
	StockError string           `json:"stock_error"`
	Matches    []ShopSuggestion `json:"matches"`
}

// ShopSuggestion is a customer with the same e-mail address.
type ShopSuggestion struct {
	ID             uuid.UUID `json:"id"`
	CompanyName    string    `json:"company_name"`
	CustomerNumber string    `json:"customer_number"`
	Zip            string    `json:"zip"`
	City           string    `json:"city"`
}

func (s *ShopService) OrderDetail(ctx context.Context, tenant, id uuid.UUID) (*ShopOrderDetail, error) {
	order, err := s.repo.Get(ctx, tenant, id)
	if err != nil {
		return nil, err
	}
	return s.detail(ctx, order)
}

func (s *ShopService) detail(ctx context.Context, order *domain.ShopOrder) (*ShopOrderDetail, error) {
	detail := &ShopOrderDetail{ShopOrder: order, Stock: []ShopStockLine{}, Matches: []ShopSuggestion{}}
	if !order.Pending() {
		return detail, nil
	}
	customers, err := s.repo.SameEmail(ctx, order.TenantID, order.Email)
	if err != nil {
		return nil, err
	}
	for _, c := range customers {
		detail.Matches = append(detail.Matches, ShopSuggestion{ID: c.ID, CompanyName: c.CompanyName, CustomerNumber: c.CustomerNumber, Zip: c.BillingAddressZip, City: c.BillingAddressCity})
	}
	if order.ProjectID != nil {
		return detail, nil // its own reservations would count against it
	}
	if detail.Stock, err = s.stock(ctx, order); err != nil {
		detail.Stock, detail.StockError = []ShopStockLine{}, "Die Verfügbarkeit konnte gerade nicht geprüft werden."
	}
	return detail, nil
}

func (s *ShopService) stock(ctx context.Context, order *domain.ShopOrder) ([]ShopStockLine, error) {
	if s.catalog == nil {
		return nil, apperrors.New("SHOP_NOT_READY", "Die Verfügbarkeit konnte gerade nicht geprüft werden.", 503)
	}
	start, end := shopBounds(order)
	quote, err := s.catalog.Quote(ctx, order.TenantID, domain.ShopQuoteQuery{Start: start, End: end, Lines: order.Lines(), Accepted: true})
	if err != nil {
		return nil, err
	}
	stock := make([]ShopStockLine, len(order.Items))
	for i, line := range quote.Lines {
		stock[i] = ShopStockLine{Quantity: order.Items[i].Quantity, Available: line.Available, Missing: append([]domain.ShopContent{}, line.Missing...), Gone: !line.Found}
	}
	return stock, nil
}

// shopBounds writes the period the way the other services read it: whole days
// as dates, so that they are billed as such.
func shopBounds(order *domain.ShopOrder) (string, string) {
	start, end := order.StartsAt.UTC().Format("2006-01-02T15:04:05Z07:00"), order.EndsAt.UTC().Format("2006-01-02T15:04:05Z07:00")
	if rental.Midnight(order.StartsAt) {
		start = rental.Day(order.StartsAt).Format("2006-01-02")
	}
	if rental.Midnight(order.EndsAt) {
		end = rental.LastDay(order.EndsAt).Format("2006-01-02")
	}
	return start, end
}

func (s *ShopService) SaveNote(ctx context.Context, tenant, id uuid.UUID, note string) error {
	if err := domain.NormalizeShopMessage("Die interne Notiz", &note); err != nil {
		return err
	}
	return s.repo.SaveNote(ctx, tenant, id, note)
}

func (s *ShopService) Reject(ctx context.Context, tenant, id, actor uuid.UUID, message string) (*ShopOrderDetail, error) {
	if err := domain.NormalizeShopMessage("Die Nachricht", &message); err != nil {
		return nil, err
	}
	order, err := s.repo.Reject(ctx, tenant, id, actor, message)
	if err != nil {
		return nil, err
	}
	s.wake()
	return s.detail(ctx, order)
}
