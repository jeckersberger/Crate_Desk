package application

import (
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// The types in this file are all the public learns. They are written out on
// purpose: an internal model with a new field must not end up on the internet.

type ShopInfoCompany struct {
	Name   string `json:"name"`
	Email  string `json:"email"`
	Phone  string `json:"phone"`
	Street string `json:"street"`
	Zip    string `json:"zip"`
	City   string `json:"city"`
}

type ShopInfo struct {
	Company          ShopInfoCompany   `json:"company"`
	Mode             string            `json:"mode"`
	ShowPrices       bool              `json:"show_prices"`
	Pickup           bool              `json:"pickup"`
	Delivery         bool              `json:"delivery"`
	DeliveryCost     ShopDeliveryTerms `json:"delivery_cost"`
	Greeting         string            `json:"greeting"`
	Terms            string            `json:"terms"`
	TermsVersion     string            `json:"terms_version"`
	Kleinunternehmer bool              `json:"kleinunternehmer"`
	VatRate          int64             `json:"vat_rate"`
	LeadHours        int               `json:"lead_hours"`
	MaxDays          int               `json:"max_days"`
	EarliestDay      string            `json:"earliest_day"`
}

// ShopDeliveryTerms announces what a delivery costs before a place is known.
type ShopDeliveryTerms struct {
	Mode string `json:"mode"`
	// Flat and FreeFrom are final prices; nil when they do not apply.
	Flat     *int64 `json:"flat"`
	FreeFrom *int64 `json:"free_from"`
}

// ShopDeliveryCost is the delivery of one cart or order; without a price it is on request.
type ShopDeliveryCost struct {
	Price *ShopPrice `json:"price"`
	Km    *int       `json:"km"`
}

type ShopPrice struct {
	Net   int64 `json:"net"`
	Gross int64 `json:"gross"`
}

type ShopTotal struct {
	Net   int64 `json:"net"`
	Vat   int64 `json:"vat"`
	Gross int64 `json:"gross"`
}

// ShopCard is one item in the list. Price and availability need a period.
type ShopCard struct {
	domain.ShopRef
	Name        string     `json:"name"`
	Description string     `json:"description"`
	CategoryID  *uuid.UUID `json:"category_id"`
	PhotoID     *uuid.UUID `json:"photo_id"`
	Available   *bool      `json:"available"`
	Price       *ShopPrice `json:"price"`
}

type ShopSuggested struct {
	ShopCard
	Quantity int `json:"quantity"`
}

type ShopArticle struct {
	domain.ShopRef
	Name        string               `json:"name"`
	Description string               `json:"description"`
	CategoryID  *uuid.UUID           `json:"category_id"`
	PhotoIDs    []uuid.UUID          `json:"photo_ids"`
	Included    []domain.ShopContent `json:"included"`
	Suggestions []ShopSuggested      `json:"suggestions"`
}

// ShopCartLine never says more than how many of the wanted pieces are free.
type ShopCartLine struct {
	domain.ShopLine
	Found     bool                 `json:"found"`
	Name      string               `json:"name"`
	Unit      string               `json:"unit"`
	Available int                  `json:"available"`
	Price     *ShopPrice           `json:"price"`
	Included  []domain.ShopContent `json:"included"`
}

type ShopCart struct {
	Days      int               `json:"days"`
	Lines     []ShopCartLine    `json:"lines"`
	Total     *ShopTotal        `json:"total"`
	Complete  bool              `json:"complete"`  // every line has a price
	Delivery  *ShopDeliveryCost `json:"delivery"`  // nil without a place
	Available bool              `json:"available"` // everything is free
}

type ShopOrderRequest struct {
	OperationID uuid.UUID `json:"operation_id"`
	// Language is what the page was shown in; the handler reads it from the header.
	Language string            `json:"-"`
	Mode     string            `json:"mode"`
	Start    string            `json:"start"`
	End      string            `json:"end"`
	Lines    []domain.ShopLine `json:"lines"`
	// ExpectedGross is the total the customer has seen, absent without prices.
	ExpectedGross *int64 `json:"expected_gross"`
	TermsVersion  string `json:"terms_version"`
	TermsAccepted bool   `json:"terms_accepted"`
	domain.ShopContactDetails
	// Website is invisible to people; only simple bots fill it in.
	Website string `json:"website"`
}

type ShopReceipt struct {
	Number string `json:"number"`
	Token  string `json:"token"`
}

type ShopStatusLine struct {
	Name     string               `json:"name"`
	Unit     string               `json:"unit"`
	Quantity int                  `json:"quantity"`
	Included []domain.ShopContent `json:"included"`
	Price    *ShopPrice           `json:"price"`
}

// ShopStatus is the order as its customer sees it.
type ShopStatus struct {
	Number           string            `json:"number"`
	Status           string            `json:"status"`
	Mode             string            `json:"mode"`
	CreatedAt        time.Time         `json:"created_at"`
	StartsAt         time.Time         `json:"starts_at"`
	EndsAt           time.Time         `json:"ends_at"`
	Fulfilment       string            `json:"fulfilment"`
	Lines            []ShopStatusLine  `json:"lines"`
	PricesShown      bool              `json:"prices_shown"`
	Kleinunternehmer bool              `json:"kleinunternehmer"`
	VatRate          int64             `json:"vat_rate"`
	Total            *ShopTotal        `json:"total"`
	Complete         bool              `json:"complete"`
	Delivery         *ShopDeliveryCost `json:"delivery"`
	Message          string            `json:"message"`
	CanWithdraw      bool              `json:"can_withdraw"`
}

func shopStatus(o *domain.ShopOrder) *ShopStatus {
	status := &ShopStatus{Number: o.Number, Status: o.Status, Mode: o.Mode, CreatedAt: o.CreatedAt, StartsAt: o.StartsAt, EndsAt: o.EndsAt, Fulfilment: o.Fulfilment,
		PricesShown: o.PricesShown, Kleinunternehmer: o.Kleinunternehmer, VatRate: o.VatRate, Message: o.Message,
		CanWithdraw: o.Status == domain.ShopOpen || o.Status == domain.ShopQuoted, Complete: o.PricesShown && o.FullyPriced(), Delivery: shopDelivery(o)}
	if o.Pending() {
		status.Status = "received"
	}
	prices := make([]*ShopPrice, len(o.Items))
	if o.PricesShown {
		prices, status.Total = shopLinePrices(o), shopTotal(o)
	}
	for i, item := range o.Items {
		status.Lines = append(status.Lines, ShopStatusLine{Name: item.Name, Unit: item.Unit, Quantity: item.Quantity, Included: item.Included, Price: prices[i]})
	}
	return status
}
