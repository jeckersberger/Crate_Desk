package domain

import (
	"math/big"
	"time"
)

// CashDiscount ist vereinbartes Skonto: Prozentsatz in Basispunkten und Frist in Tagen ab
// Rechnungsdatum. Beide Werte sind gesetzt oder beide null.
type CashDiscount struct {
	CashDiscountPct  int64 `json:"cash_discount_pct"`
	CashDiscountDays int   `json:"cash_discount_days"`
}

// Offered meldet, ob Skonto vereinbart ist.
func (c CashDiscount) Offered() bool { return c.CashDiscountPct > 0 && c.CashDiscountDays > 0 }

// HasCashDiscount meldet, ob die Rechnung Skonto anbietet; nur Forderungen können das.
func (i *Invoice) HasCashDiscount() bool {
	return i.Offered() && contains(PayableTypes, i.InvoiceType) && i.TotalGross > 0
}

// CashDiscountUntil ist der letzte Tag, an dem der Kunde Skonto abziehen darf.
func (i *Invoice) CashDiscountUntil() string {
	date, err := time.Parse("2006-01-02", i.InvoiceDate)
	if err != nil {
		return ""
	}
	return date.AddDate(0, 0, i.CashDiscountDays).Format("2006-01-02")
}

// CashDiscountOffered ist der Abzug laut Beleg. Er hängt nur am Rechnungsbetrag, damit das
// Dokument nach Zahlungen und Gutschriften gleich bleibt.
func (i *Invoice) CashDiscountOffered() int64 {
	if !i.HasCashDiscount() {
		return 0
	}
	return roundDiv(i.TotalGross*i.CashDiscountPct, BasisPoints)
}

// CashDiscountAmount ist der mögliche Abzug in Cent. Gutgeschriebenes zählt nicht mit, und
// Skonto gibt es je Rechnung nur einmal.
func (i *Invoice) CashDiscountAmount() int64 {
	if !i.HasCashDiscount() || i.AmountDiscounted > 0 {
		return 0
	}
	return roundDiv(max(i.TotalGross-i.AmountCredited, 0)*i.CashDiscountPct, BasisPoints)
}

// DiscountGroups verteilt einen Bruttoabzug auf die Steuersätze einer Rechnung und rechnet je
// Satz die Umsatzsteuer heraus. Alle Teile zusammen ergeben genau den Abzug.
func DiscountGroups(amount int64, groups []VatGroup) []VatGroup {
	total := int64(0)
	for _, group := range groups {
		total += group.Net + group.Vat
	}
	if amount == 0 || total == 0 {
		return nil
	}
	result, share, before := make([]VatGroup, 0, len(groups)), int64(0), int64(0)
	for _, group := range groups {
		share += group.Net + group.Vat
		until := mulDiv(amount, share, total)
		gross := until - before
		before = until
		vat := roundDiv(gross*group.Rate, BasisPoints+group.Rate)
		result = append(result, VatGroup{Rate: group.Rate, Net: gross - vat, Vat: vat})
	}
	return result
}

// mulDiv rechnet a x b / c kaufmännisch gerundet; das Zwischenergebnis darf größer als int64 werden.
func mulDiv(a, b, c int64) int64 {
	value, divisor := new(big.Int).Mul(big.NewInt(a), big.NewInt(b)), big.NewInt(c)
	negative := value.Sign()*divisor.Sign() < 0
	value.Abs(value)
	divisor.Abs(divisor)
	value.Add(value, new(big.Int).Quo(divisor, big.NewInt(2))).Quo(value, divisor)
	if negative {
		value.Neg(value)
	}
	return value.Int64()
}

// SumVat ist die Umsatzsteuer aller Gruppen.
func SumVat(groups []VatGroup) int64 {
	sum := int64(0)
	for _, group := range groups {
		sum += group.Vat
	}
	return sum
}
