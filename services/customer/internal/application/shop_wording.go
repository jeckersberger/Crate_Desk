package application

import (
	"fmt"
	"strings"
	"time"

	"github.com/jeckersberger/EquipFlow/pkg/common/rental"
	"github.com/jeckersberger/EquipFlow/services/customer/internal/domain"
)

// shopWording holds what a customer of the web shop gets in writing: the mails
// and the texts of the quote. The page itself is translated in the browser.
type shopWording struct {
	greeting, request, order, period, total, status string
	// Each sentence gets "request" or "order" and the number.
	received, receivedText, confirmed, confirmedText, rejected, rejectedText string
	subject, smallBusiness, vat, onRequest                                   string
	// rental reads "<item>, rental <start> to <end>" like in the form for quotes.
	rental string
	// delivery names the place in the quote; the others complete the total in a mail.
	delivery, deliveryIncluded, deliveryOpen string
	day, clock                               string
	money                                    func(cents int64) string
	percent                                  func(rate int64) string
}

var shopWordings = map[string]shopWording{
	"de": {
		greeting: "Guten Tag,", request: "Anfrage", order: "Bestellung", period: "Mietzeitraum: %s", total: "Gesamtpreis: %s",
		status:   "Den aktuellen Stand sehen Sie jederzeit hier: %s",
		received: "Eingang Ihrer %s %s", receivedText: "Ihre %s %s ist bei uns eingegangen. Ein Mietvertrag kommt erst zustande, wenn wir sie bestätigen.",
		confirmed: "%s %s bestätigt", confirmedText: "wir bestätigen Ihre %s %s. Damit ist die Miete verbindlich vereinbart.",
		rejected: "Zu Ihrer %s %s", rejectedText: "leider können wir Ihre %s %s nicht annehmen.",
		subject: "Ihre %s %s im Webshop", smallBusiness: " (gemäß § 19 UStG ohne Umsatzsteuer)", vat: " inkl. %s %% MwSt.",
		onRequest: ", zuzüglich der Artikel mit Preis auf Anfrage",
		rental:    "%s, Miete %s bis %s", delivery: "Lieferung nach %s",
		deliveryIncluded: ", Lieferung enthalten", deliveryOpen: ", zuzüglich Lieferkosten", day: "02.01.2006", clock: ", 15:04 Uhr",
		money:   func(cents int64) string { return grouped(cents, ".", ",") + " €" },
		percent: func(rate int64) string { return strings.Replace(percent(rate), ".", ",", 1) },
	},
	"en": {
		greeting: "Hello,", request: "request", order: "order", period: "Rental period: %s", total: "Total: %s",
		status:   "You can check the current status here at any time: %s",
		received: "We have received your %s %s", receivedText: "We have received your %s %s. A rental contract only comes into effect once we confirm it.",
		confirmed: "Your %s %s is confirmed", confirmedText: "We confirm your %s %s. The rental is now binding.",
		rejected: "About your %s %s", rejectedText: "Unfortunately we cannot accept your %s %s.",
		subject: "Your %s %s in our web shop", smallBusiness: " (no VAT charged according to § 19 UStG, German small business rule)", vat: " incl. %s%% VAT",
		onRequest: ", plus the items with a price on request",
		rental:    "%s, rental %s to %s", delivery: "Delivery to %s",
		deliveryIncluded: ", delivery included", deliveryOpen: ", plus delivery costs", day: "2 Jan 2006", clock: ", 15:04",
		money:   func(cents int64) string { return grouped(cents, ",", ".") + " EUR" },
		percent: percent,
	},
}

// wordingFor falls back to German for everything unknown.
func wordingFor(code string) shopWording {
	if w, ok := shopWordings[code]; ok {
		return w
	}
	return shopWordings["de"]
}

func (w shopWording) what(o *domain.ShopOrder) string {
	if o.Mode == domain.ShopOrdered {
		return w.order
	}
	return w.request
}

func (w shopWording) bounds(from, until time.Time) (string, string) {
	bound := func(at time.Time, whole bool) string {
		at = at.In(rental.Berlin)
		if whole {
			return at.Format(w.day)
		}
		return at.Format(w.day + w.clock)
	}
	last := until
	if rental.Midnight(until) {
		last = rental.LastDay(until)
	}
	return bound(from, rental.Midnight(from)), bound(last, rental.Midnight(until))
}

func (w shopWording) span(from, until time.Time) string {
	start, end := w.bounds(from, until)
	if start == end {
		return start
	}
	return start + " – " + end
}

func (w shopWording) price(o *domain.ShopOrder) string {
	text := fmt.Sprintf(w.total, w.money(o.TotalGross))
	if o.Kleinunternehmer {
		text += w.smallBusiness
	} else {
		text += fmt.Sprintf(w.vat, w.percent(o.VatRate))
	}
	if !o.FullyPriced() {
		text += w.onRequest
	}
	if o.Fulfilment == domain.ShopDelivery {
		if o.DeliveryNet != nil {
			text += w.deliveryIncluded
		} else {
			text += w.deliveryOpen
		}
	}
	return text
}

func percent(rate int64) string {
	return strings.TrimSuffix(fmt.Sprintf("%.2f", float64(rate)/100), ".00")
}

func grouped(cents int64, thousands, decimal string) string {
	whole := fmt.Sprint(cents / 100)
	for at := len(whole) - 3; at > 0; at -= 3 {
		whole = whole[:at] + thousands + whole[at:]
	}
	return fmt.Sprintf("%s%s%02d", whole, decimal, cents%100)
}
