package application

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// ShopAcceptBudget is how long accepting may take: the project books every item
// one by one. What is left over continues when the button is pressed again.
const ShopAcceptBudget = 140 * time.Second

const (
	acceptQuote   = "quote"
	acceptConfirm = "confirm"
)

type ShopAcceptRequest struct {
	Action     string     `json:"action"`
	CustomerID *uuid.UUID `json:"customer_id"`
	// NewCustomer creates a customer from the details of the order.
	NewCustomer bool `json:"new_customer"`
	// AllowShortage confirms although not everything is free.
	AllowShortage bool   `json:"allow_shortage"`
	Message       string `json:"message"`
}

type ShopAcceptResult struct {
	Order *ShopOrderDetail `json:"order"`
	// Shortages is what the project could not reserve.
	Shortages []domain.ShopShortage `json:"shortages"`
}

// Accept turns an order into a quote or directly into a confirmed project. All
// steps are recorded, so repeating the call continues and never doubles anything.
func (s *ShopService) Accept(ctx context.Context, tenant, id, actor uuid.UUID, authorization string, req ShopAcceptRequest) (*ShopAcceptResult, error) {
	if req.Action != acceptQuote && req.Action != acceptConfirm {
		return nil, apperrors.ErrBadRequest
	}
	if err := domain.NormalizeShopMessage("Die Nachricht", &req.Message); err != nil {
		return nil, err
	}
	// A closed browser tab must not stop in the middle.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ShopAcceptBudget)
	defer cancel()
	order, err := s.repo.Get(ctx, tenant, id)
	if err != nil {
		return nil, err
	}
	confirm := req.Action == acceptConfirm
	if confirm && order.Pending() {
		if err := s.checkConfirm(ctx, order, req); err != nil {
			return nil, err
		}
	}
	acceptance := domain.ShopAcceptance{Tenant: tenant, Order: id, Actor: actor, Confirm: confirm, CustomerID: req.CustomerID}
	if req.CustomerID == nil && req.NewCustomer {
		if acceptance.NewCustomer, acceptance.NewContact, err = shopCustomer(order); err != nil {
			return nil, err
		}
	}
	if order, err = s.repo.Begin(ctx, acceptance); err != nil {
		return nil, err
	}
	result := &ShopAcceptResult{Shortages: []domain.ShopShortage{}}
	if order.Status != domain.ShopConfirmed {
		quote, err := s.settleQuote(ctx, authorization, order)
		if err != nil {
			return nil, err
		}
		if confirm {
			if order, result.Shortages, err = s.confirm(ctx, authorization, order, quote, actor, req.Message); err != nil {
				return nil, err
			}
		} else if order, err = s.repo.Get(ctx, tenant, id); err != nil {
			return nil, err
		}
	}
	result.Order, err = s.detail(ctx, order)
	return result, err
}

func (s *ShopService) checkConfirm(ctx context.Context, order *domain.ShopOrder, req ShopAcceptRequest) error {
	if order.QuoteID == nil && !order.FullyPriced() {
		return apperrors.New("SHOP_PRICE_MISSING", "Mindestens eine Position hat noch keinen Preis. Bitte zuerst „Angebot erstellen“ wählen und die Preise dort eintragen.", 409)
	}
	if order.ProjectID != nil || req.AllowShortage {
		return nil
	}
	stock, err := s.stock(ctx, order)
	if err != nil {
		return err
	}
	missing := []domain.ShopShortage{}
	for i, line := range stock {
		if line.Available < line.Quantity {
			missing = append(missing, domain.ShopShortage{Name: order.Items[i].Name, Missing: int64(line.Quantity - line.Available)})
		}
	}
	if len(missing) > 0 {
		return details(apperrors.New("SHOP_SHORTAGE", "Nicht alles ist im gewünschten Zeitraum frei.", 409), missing)
	}
	return nil
}

// settleQuote returns the quote of the order and writes it when there is none.
func (s *ShopService) settleQuote(ctx context.Context, authorization string, order *domain.ShopOrder) (*domain.ShopQuoteDocument, error) {
	if order.QuoteID != nil {
		quote, err := s.booking.Quote(ctx, authorization, *order.QuoteID)
		if err == nil || !apperrors.Is(err, apperrors.ErrNotFound) {
			return quote, err
		}
		// The draft was deleted; the order gets a new one.
	}
	code := ""
	if order.CustomerID != nil {
		var err error
		if code, err = s.repo.CustomerLanguage(ctx, order.TenantID, *order.CustomerID); err != nil {
			return nil, err
		}
	}
	if code == "" {
		code = order.Language
	}
	quote, err := s.booking.CreateQuote(ctx, authorization, shopQuoteDraft(order, code))
	if err != nil {
		return nil, err
	}
	current, err := s.repo.KeepQuote(ctx, order.TenantID, order.ID, quote)
	if err != nil {
		return nil, err
	}
	if !current.Pending() {
		return nil, apperrors.Wrap(domain.ErrShopState, "Die Bestellung wurde inzwischen zurückgezogen oder abgelehnt. Das Angebot "+quote.Number+" wird nicht mehr gebraucht.")
	}
	return quote, nil
}

func (s *ShopService) confirm(ctx context.Context, authorization string, order *domain.ShopOrder, quote *domain.ShopQuoteDocument, actor uuid.UUID, message string) (*domain.ShopOrder, []domain.ShopShortage, error) {
	shortages := []domain.ShopShortage{}
	if !order.FullyPriced() {
		for _, item := range quote.Items {
			if item.UnitPrice == 0 {
				return nil, nil, apperrors.New("SHOP_PRICE_MISSING", "Im Angebot "+quote.Number+" fehlt noch mindestens ein Preis. Bitte dort eintragen und danach erneut bestätigen.", 409)
			}
		}
	}
	steps := []string{}
	switch quote.Status {
	case "draft":
		steps = []string{"sent", "accepted"}
	case "sent":
		steps = []string{"accepted"}
	case "accepted":
	default:
		return nil, nil, apperrors.New("SHOP_QUOTE_CLOSED", "Das Angebot "+quote.Number+" wurde abgelehnt oder ist abgelaufen. Bitte im Angebot wieder auf Entwurf setzen und danach erneut bestätigen.", 409)
	}
	for _, status := range steps {
		if err := s.booking.SetQuoteStatus(ctx, authorization, quote.ID, status); err != nil {
			return nil, nil, err
		}
	}
	project := quote.ProjectID
	if project == nil {
		created, missing, err := s.booking.CreateProject(ctx, authorization, shopProjectDraft(order, quote))
		if err != nil {
			return nil, nil, err
		}
		project, shortages = &created, append(shortages, missing...)
	}
	if err := s.repo.KeepProject(ctx, order.TenantID, order.ID, *project); err != nil {
		return nil, nil, err
	}
	if quote.ProjectID == nil {
		if err := s.booking.LinkProject(ctx, authorization, quote.ID, *project); err != nil {
			return nil, nil, err
		}
	}
	confirmed, err := s.repo.Confirm(ctx, order.TenantID, order.ID, actor, message)
	if err != nil {
		return nil, nil, err
	}
	s.wake()
	s.logger.Info().Str("order_id", order.ID.String()).Str("project_id", project.String()).Msg("shop order confirmed")
	return confirmed, shortages, nil
}

func shopCustomer(o *domain.ShopOrder) (*domain.Customer, *domain.Contact, error) {
	now := time.Now()
	customer := &domain.Customer{ID: uuid.New(), TenantID: o.TenantID, CompanyName: o.Name, Email: o.Email, Phone: o.Phone, IsActive: true,
		BillingAddressStreet: o.Street, BillingAddressZip: o.Zip, BillingAddressCity: o.City, BillingAddressCountry: o.Country,
		ShippingAddressStreet: o.DeliveryStreet, ShippingAddressZip: o.DeliveryZip, ShippingAddressCity: o.DeliveryCity, CreatedAt: now, UpdatedAt: now}
	if o.Language != "de" {
		customer.DocumentLanguage = o.Language
	}
	if o.Fulfilment == domain.ShopDelivery {
		customer.ShippingAddressCountry = o.Country
	}
	var contact *domain.Contact
	if o.Company != "" {
		customer.CompanyName = o.Company
		first, last := "", o.Name
		if at := strings.LastIndex(o.Name, " "); at > 0 {
			first, last = strings.TrimSpace(o.Name[:at]), o.Name[at+1:]
		}
		if first == "" {
			first = "–" // contacts need both names
		}
		contact = &domain.Contact{ID: uuid.New(), TenantID: o.TenantID, CustomerID: customer.ID, FirstName: first, LastName: last, Email: o.Email, Phone: o.Phone, IsPrimary: true}
		if err := contact.Normalize(); err != nil {
			return nil, nil, err
		}
	}
	return customer, contact, customer.Normalize()
}

// shorten keeps texts within what a quote can hold.
func shorten(text string, limit int) string {
	if letters := []rune(text); len(letters) > limit {
		return string(letters[:limit-1]) + "…"
	}
	return text
}

func shopAddress(street, zip, city, country string) string {
	address := street + "\n" + zip + " " + city
	if country != "" && country != "DE" {
		address += "\n" + country
	}
	return address
}

func shopQuoteDraft(o *domain.ShopOrder, code string) domain.ShopQuoteDraft {
	words := wordingFor(code)
	start, end := words.bounds(o.StartsAt, o.EndsAt)
	draft := domain.ShopQuoteDraft{ShopOrderID: o.ID, CustomerID: o.CustomerID, CustomerName: o.Name, CustomerEmail: o.Email,
		CustomerAddress: shopAddress(o.Street, o.Zip, o.City, o.Country), Subject: fmt.Sprintf(words.subject, words.what(o), o.Number), Language: code,
		Kleinunternehmer: o.Kleinunternehmer, Items: []domain.ShopQuotePosition{}}
	notes := []string{"Aus dem Webshop, " + o.Number, "Mietzeitraum: " + rental.FormatPeriod(o.StartsAt, o.EndsAt)}
	if o.Company != "" {
		draft.CustomerName = o.Company
		notes = append(notes, "Ansprechperson: "+o.Name)
	}
	notes = append(notes, "Telefon: "+o.Phone)
	if o.Fulfilment == domain.ShopDelivery {
		notes = append(notes, "Lieferung an: "+strings.ReplaceAll(shopAddress(o.DeliveryStreet, o.DeliveryZip, o.DeliveryCity, ""), "\n", ", ")+shopDeliveryNote(o))
	} else {
		notes = append(notes, "Der Kunde holt ab.")
	}
	if o.Remark != "" {
		notes = append(notes, "Bemerkung: "+o.Remark)
	}
	for _, item := range o.Items {
		article, id := item.ShopRef, item.ID
		position := domain.ShopQuotePosition{Description: fmt.Sprintf(words.rental, item.Name, start, end), Quantity: json.Number(strconv.Itoa(item.Quantity)), Unit: item.Unit, Article: &article}
		if item.Consumable {
			position.Description, position.Section = item.Name, "consumable"
		} else {
			position.Section, position.Category = "rental", shorten(item.Category, 100)
			position.Duration, position.DurationUnit = json.Number(strconv.Itoa(o.Days)), "Tage"
		}
		if len(item.Included) > 0 {
			parts := make([]string, len(item.Included))
			for i, part := range item.Included {
				parts[i] = fmt.Sprintf("%d × %s", part.Quantity, part.Name)
			}
			position.Contents = shorten(strings.Join(parts, "\n"), 5000)
		}
		if item.Kind == domain.ShopDevice {
			position.EquipmentID = &id
		}
		if item.UnitPriceNet != nil {
			if position.UnitPrice = *item.UnitPriceNet; !item.Consumable && item.DayRateNet*int64(o.Days) == position.UnitPrice {
				position.DurationRate = item.DayRateNet
			}
		} else {
			notes = append(notes, "Preis fehlt noch: "+item.Name)
		}
		draft.Items = append(draft.Items, position)
	}
	if o.DeliveryNet != nil && *o.DeliveryNet > 0 {
		draft.Items = append(draft.Items, domain.ShopQuotePosition{Description: fmt.Sprintf(words.delivery, shorten(o.DeliveryZip+" "+o.DeliveryCity, 130)),
			Quantity: "1", Unit: "pauschal", UnitPrice: *o.DeliveryNet, Section: shopTransport})
	}
	draft.Notes = shorten(strings.Join(notes, "\n"), 5000)
	return draft
}

func shopProjectDraft(o *domain.ShopOrder, quote *domain.ShopQuoteDocument) domain.ShopProjectDraft {
	name := o.Name
	if o.Company != "" {
		name = o.Company
	}
	draft := domain.ShopProjectDraft{QuoteID: quote.ID, QuoteNumber: quote.Number, CustomerID: o.CustomerID, Name: "Webshop " + o.Number + " – " + name,
		StartAt: o.StartsAt.UTC().Format(time.RFC3339), EndAt: o.EndsAt.UTC().Format(time.RFC3339),
		ContactName: o.Name, ContactEmail: o.Email, ContactPhone: o.Phone, Budget: quote.TotalNet, Positions: []domain.ShopQuotePosition{}}
	for _, position := range quote.Items {
		// The delivery is nothing to reserve; the project gets its address below.
		if position.Section != shopTransport || position.Article != nil || position.EquipmentID != nil {
			draft.Positions = append(draft.Positions, position)
		}
	}
	if o.Fulfilment == domain.ShopDelivery {
		draft.VenueAddress = strings.ReplaceAll(shopAddress(o.DeliveryStreet, o.DeliveryZip, o.DeliveryCity, o.Country), "\n", ", ")
	}
	return draft
}
