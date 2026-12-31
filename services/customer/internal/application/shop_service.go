package application

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

const (
	// companyAge is how long the shop keeps using the company it read.
	companyAge   = 30 * time.Second
	maxShopPage  = 1000
	ShopPageSize = 24
)

// ShopService runs the web shop of the installation: the public part here, the
// part for staff in the files next to it.
type ShopService struct {
	repo    domain.ShopRepository
	catalog domain.ShopCatalog
	booking domain.ShopBooking
	// wake starts sending notices and mails soon; it never waits.
	wake   func()
	logger zerolog.Logger
	now    func() time.Time

	mu      sync.Mutex
	company *domain.ShopCompany
	read    time.Time
	roads   shopRoads
}

// NewShopService needs a nil catalog when the services share no credential;
// the shop then stays closed.
func NewShopService(repo domain.ShopRepository, catalog domain.ShopCatalog, booking domain.ShopBooking, wake func(), logger zerolog.Logger) *ShopService {
	if wake == nil {
		wake = func() {}
	}
	return &ShopService{repo: repo, catalog: catalog, booking: booking, wake: wake, now: time.Now, logger: logger.With().Str("service", "shop").Logger()}
}

// WithClock replaces the time in tests.
func (s *ShopService) WithClock(now func() time.Time) *ShopService {
	s.now = now
	return s
}

// shopFront is the open shop a public request works with.
type shopFront struct {
	company  *domain.ShopCompany
	settings *domain.ShopSettings
}

// open answers "not found" for everything as long as the shop is off.
func (s *ShopService) open(ctx context.Context) (*shopFront, error) {
	if s.catalog == nil {
		return nil, apperrors.ErrNotFound
	}
	company, err := s.currentCompany(ctx)
	if err != nil {
		return nil, err
	}
	settings, err := s.repo.Settings(ctx, company.TenantID)
	if err != nil {
		return nil, err
	}
	if !settings.Enabled {
		return nil, apperrors.ErrNotFound
	}
	return &shopFront{company: company, settings: settings}, nil
}

func (s *ShopService) currentCompany(ctx context.Context) (*domain.ShopCompany, error) {
	s.mu.Lock()
	company, read := s.company, s.read
	s.mu.Unlock()
	if company != nil && s.now().Sub(read) < companyAge {
		return company, nil
	}
	company, err := s.catalog.Company(ctx)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.company, s.read = company, s.now()
	s.mu.Unlock()
	return company, nil
}

// Info is what the public page needs before anything is chosen.
func (s *ShopService) Info(ctx context.Context) (*ShopInfo, error) {
	shop, err := s.open(ctx)
	if err != nil {
		return nil, err
	}
	c, o := shop.company, shop.settings
	return &ShopInfo{Company: ShopInfoCompany{Name: c.Name, Email: c.Email, Phone: c.Phone, Street: c.Street, Zip: c.Zip, City: c.City},
		Mode: o.Mode, ShowPrices: o.ShowPrices, Pickup: o.Pickup, Delivery: o.Delivery, Greeting: o.Greeting, Terms: o.Terms, TermsVersion: o.TermsVersion(),
		DeliveryCost: shopDeliveryTerms(shop), Kleinunternehmer: c.Kleinunternehmer, VatRate: c.VatRate(), MaxDays: o.MaxDays, LeadHours: o.LeadHours,
		EarliestDay: rental.Day(s.now().Add(time.Duration(o.LeadHours) * time.Hour)).Format(time.DateOnly)}, nil
}

func (s *ShopService) Categories(ctx context.Context) ([]domain.ShopCategory, error) {
	shop, err := s.open(ctx)
	if err != nil {
		return nil, err
	}
	return s.catalog.Categories(ctx, shop.company.TenantID)
}

// Items lists one page of the offer, with a period also price and availability.
func (s *ShopService) Items(ctx context.Context, query domain.ShopQuery, start, end string) ([]ShopCard, int64, error) {
	shop, err := s.open(ctx)
	if err != nil {
		return nil, 0, err
	}
	query.Search = strings.TrimSpace(query.Search)
	if utf8.RuneCountInString(query.Search) > 100 || !utf8.ValidString(query.Search) || strings.ContainsRune(query.Search, 0) {
		return nil, 0, apperrors.Wrap(apperrors.ErrBadRequest, "Der Suchtext darf höchstens 100 Zeichen lang sein.")
	}
	query.Page, query.PerPage = min(max(query.Page, 1), maxShopPage), ShopPageSize
	period := start != "" || end != ""
	if period {
		if _, err := s.checkPeriod(shop.settings, start, end); err != nil {
			return nil, 0, err
		}
	}
	items, total, err := s.catalog.Items(ctx, shop.company.TenantID, query)
	if err != nil || len(items) == 0 {
		return []ShopCard{}, total, err
	}
	cards, err := s.cards(ctx, shop, items)
	if err != nil || !period {
		return cards, total, err
	}
	lines := make([]domain.ShopLine, len(items))
	for i, item := range items {
		lines[i] = domain.ShopLine{ShopRef: item.ShopRef, Quantity: 1}
	}
	quote, err := s.catalog.Quote(ctx, shop.company.TenantID, domain.ShopQuoteQuery{Start: start, End: end, Lines: lines, Separate: true})
	if err != nil {
		return nil, 0, err
	}
	for i, line := range quote.Lines {
		available := line.Available > 0
		cards[i].Available = &available
		if shop.settings.ShowPrices && line.Priced {
			cards[i].Price = shop.price(line.UnitPriceNet)
		}
	}
	return cards, total, nil
}

func (f *shopFront) price(net int64) *ShopPrice {
	return &ShopPrice{Net: net, Gross: net + domain.ShopVat(net, f.company.VatRate())}
}

// cards adds one picture each. Without a picture service the offer still shows.
func (s *ShopService) cards(ctx context.Context, shop *shopFront, items []domain.ShopItem) ([]ShopCard, error) {
	photos, err := s.photos(ctx, shop, items)
	if err != nil {
		s.logger.Warn().Err(err).Msg("shop pictures not available")
		photos = map[domain.ShopRef][]uuid.UUID{}
	}
	cards := make([]ShopCard, len(items))
	for i, item := range items {
		cards[i] = ShopCard{ShopRef: item.ShopRef, Name: item.Name, Description: item.Description, CategoryID: item.CategoryID}
		if own := photos[item.ShopRef]; len(own) > 0 {
			cards[i].PhotoID = &own[0]
		}
	}
	return cards, nil
}

// photos finds the pictures of each item: its own first, then those of its type.
func (s *ShopService) photos(ctx context.Context, shop *shopFront, items []domain.ShopItem) (map[domain.ShopRef][]uuid.UUID, error) {
	equipment, types := []uuid.UUID{}, []uuid.UUID{}
	for _, item := range items {
		if item.Kind == domain.ShopDevice {
			equipment = append(equipment, item.ID)
		}
		types = append(types, item.PhotoTypes...)
	}
	slices.SortFunc(types, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	found, err := s.catalog.Photos(ctx, shop.company.TenantID, equipment, slices.Compact(types))
	if err != nil {
		return nil, err
	}
	own, shared := map[uuid.UUID][]uuid.UUID{}, map[uuid.UUID][]uuid.UUID{}
	for _, photo := range found {
		target := own
		if photo.ReferenceType != "equipment" {
			target = shared
		}
		target[photo.ReferenceID] = append(target[photo.ReferenceID], photo.ID)
	}
	result := map[domain.ShopRef][]uuid.UUID{}
	for _, item := range items {
		if item.Kind == domain.ShopDevice {
			result[item.ShopRef] = slices.Clone(own[item.ID])
		}
		for _, kind := range item.PhotoTypes {
			result[item.ShopRef] = append(result[item.ShopRef], shared[kind]...)
		}
	}
	return result, nil
}

// Detail describes one item; everything not in the shop is "not found".
func (s *ShopService) Detail(ctx context.Context, ref domain.ShopRef) (*ShopArticle, error) {
	shop, err := s.open(ctx)
	if err != nil {
		return nil, err
	}
	if !ref.Valid() {
		return nil, apperrors.ErrNotFound
	}
	detail, err := s.catalog.Detail(ctx, shop.company.TenantID, ref)
	if err != nil {
		return nil, err
	}
	items := []domain.ShopItem{detail.ShopItem}
	for _, suggestion := range detail.Suggestions {
		items = append(items, suggestion.ShopItem)
	}
	photos, err := s.photos(ctx, shop, items)
	if err != nil {
		s.logger.Warn().Err(err).Msg("shop pictures not available")
	}
	article := &ShopArticle{ShopRef: detail.ShopRef, Name: detail.Name, Description: detail.Description, CategoryID: detail.CategoryID,
		PhotoIDs: append([]uuid.UUID{}, photos[detail.ShopRef]...), Included: append([]domain.ShopContent{}, detail.Included...), Suggestions: []ShopSuggested{}}
	for _, suggestion := range detail.Suggestions {
		card := ShopCard{ShopRef: suggestion.ShopRef, Name: suggestion.Name, Description: suggestion.Description, CategoryID: suggestion.CategoryID}
		if own := photos[suggestion.ShopRef]; len(own) > 0 {
			card.PhotoID = &own[0]
		}
		article.Suggestions = append(article.Suggestions, ShopSuggested{ShopCard: card, Quantity: suggestion.Quantity})
	}
	return article, nil
}

func (s *ShopService) Image(ctx context.Context, id uuid.UUID, size string) ([]byte, error) {
	shop, err := s.open(ctx)
	if err != nil {
		return nil, err
	}
	if size != "large" && size != "thumbnail" {
		return nil, apperrors.ErrNotFound
	}
	return s.catalog.Image(ctx, shop.company.TenantID, id, size)
}

type shopPeriod struct{ from, until time.Time }

// checkPeriod applies the lead time and the longest rental of the company. A
// rental by whole days may start on the day on which the lead time ends.
func (s *ShopService) checkPeriod(settings *domain.ShopSettings, start, end string) (shopPeriod, error) {
	from, until, err := rental.ParseBounds(start, end)
	if err != nil {
		return shopPeriod{}, err
	}
	earliest := s.now().Add(time.Duration(settings.LeadHours) * time.Hour)
	if len(start) == len(time.DateOnly) {
		earliest = rental.DayStart(rental.Day(earliest))
	}
	if from.Before(earliest) {
		return shopPeriod{}, apperrors.New("SHOP_PERIOD", "Der früheste mögliche Mietbeginn ist "+rental.FormatStart(earliest)+".", 400)
	}
	if rental.BillingDays(from, until, rental.BillingHours24) > settings.MaxDays {
		return shopPeriod{}, apperrors.New("SHOP_PERIOD", "Der Zeitraum ist zu lang. Für längere Mieten melden Sie sich bitte direkt bei uns.", 400)
	}
	return shopPeriod{from, until}, nil
}

// Order takes the cart of the public page. Prices, stock and rules are checked
// again here; nothing the browser claims is trusted.
func (s *ShopService) Order(ctx context.Context, req ShopOrderRequest) (*ShopReceipt, error) {
	shop, err := s.open(ctx)
	if err != nil {
		return nil, err
	}
	if req.Website != "" || req.OperationID == uuid.Nil {
		return nil, apperrors.ErrBadRequest
	}
	if err := req.ShopContactDetails.Normalize(); err != nil {
		return nil, err
	}
	// The answer to the first attempt may have been lost on the way.
	stored, err := s.repo.FindOperation(ctx, shop.company.TenantID, req.OperationID)
	if err == nil {
		return receipt(stored, req)
	}
	if !errors.Is(err, apperrors.ErrNotFound) {
		return nil, err
	}
	if req.Mode != shop.settings.Mode || req.TermsVersion != shop.settings.TermsVersion() ||
		req.Fulfilment == domain.ShopPickup && !shop.settings.Pickup || req.Fulfilment == domain.ShopDelivery && !shop.settings.Delivery {
		return nil, domain.ErrShopChanged
	}
	if shop.settings.Terms != "" && !req.TermsAccepted {
		return nil, apperrors.Wrap(apperrors.ErrBadRequest, "Bitte stimmen Sie den Mietbedingungen zu.")
	}
	var to *domain.ShopDestination
	if req.Fulfilment == domain.ShopDelivery {
		to = &domain.ShopDestination{Zip: req.DeliveryZip, City: req.DeliveryCity, Country: req.Country}
	}
	cart, order, err := s.cart(ctx, shop, req.Start, req.End, req.Lines, to)
	if err != nil {
		return nil, err
	}
	if !cart.Available {
		return nil, details(domain.ErrShopStock, cart)
	}
	if shop.settings.Mode == domain.ShopOrdered && !cart.Complete {
		return nil, details(domain.ErrShopChanged, cart)
	}
	if total := cart.Total; (total == nil) != (req.ExpectedGross == nil) || total != nil && total.Gross != *req.ExpectedGross {
		return nil, details(domain.ErrShopPrice, cart)
	}
	order.ID, order.Operation, order.Language, order.ShopContactDetails = uuid.New(), req.OperationID, req.Language, req.ShopContactDetails
	if order.Token, err = newToken(); err != nil {
		return nil, err
	}
	if shop.settings.Terms != "" {
		now := s.now()
		order.TermsText, order.TermsAcceptedAt = shop.settings.Terms, &now
	}
	if stored, err = s.repo.Create(ctx, order); err != nil {
		return nil, err
	}
	s.wake()
	return receipt(stored, req)
}

// receipt repeats the answer only to who sent the order.
func receipt(order *domain.ShopOrder, req ShopOrderRequest) (*ShopReceipt, error) {
	if order.Token == "" || !strings.EqualFold(order.Email, req.Email) {
		return nil, apperrors.ErrConflict
	}
	return &ShopReceipt{Number: order.Number, Token: order.Token}, nil
}

func newToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

const tokenLength = 43 // 32 bytes

// Status shows an order to whoever holds its link.
func (s *ShopService) Status(ctx context.Context, token string) (*ShopStatus, error) {
	return s.byToken(ctx, token, s.repo.ByToken)
}

// Withdraw takes an order back that the company has not confirmed yet.
func (s *ShopService) Withdraw(ctx context.Context, token string) (*ShopStatus, error) {
	status, err := s.byToken(ctx, token, s.repo.Withdraw)
	if err == nil {
		s.wake()
	}
	return status, err
}

func (s *ShopService) byToken(ctx context.Context, token string, run func(context.Context, uuid.UUID, string) (*domain.ShopOrder, error)) (*ShopStatus, error) {
	shop, err := s.open(ctx)
	if err != nil {
		return nil, err
	}
	if len(token) != tokenLength || strings.ContainsFunc(token, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return nil, apperrors.ErrNotFound
	}
	order, err := run(ctx, shop.company.TenantID, token)
	if err != nil {
		return nil, err
	}
	return shopStatus(order), nil
}
