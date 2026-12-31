package application

import (
	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// revenueAccounts sind vierstellige Erlöskonten nach "Kontenrahmen 2026"
// (DATEV Art.-Nr. 11174 SKR03, 11175 SKR04). Alle außer
// general und smallOld tragen dort AM (automatische Errechnung der Umsatzsteuer).
type revenueAccounts struct {
	full, reduced     int64 // 19 % und 7 % Umsatzsteuer
	smallBusiness     int64 // steuerfrei nach § 19 Abs. 1 UStG, ab 2025
	smallOld          int64 // Kleinunternehmer bis 2024, seit 2026 gesperrt
	reverseEU         int64 // sonstige Leistung, steuerpflichtig im anderen EU-Land
	reverseDomestic   int64 // § 13b UStG, Leistungsempfänger schuldet die Steuer
	reverseThirdState int64 // im Drittland steuerbar
	general           int64 // Erlöse ohne Automatik
}

var revenueByChart = map[string]revenueAccounts{
	domain.ChartSKR03: {8400, 8300, 8192, 8195, 8336, 8337, 8338, 8200},
	domain.ChartSKR04: {4400, 4300, 4184, 4185, 4336, 4337, 4338, 4200},
}

// Die Steuerbefreiung für Kleinunternehmer mit eigenem Konto gilt für Umsätze ab 2025.
const smallBusinessExemptFrom = "2025-01-01"

type revenueTarget struct {
	account int64
	euVatID string // Pflichtangabe für die Zusammenfassende Meldung
	review  bool   // kein eindeutiges Konto, bitte prüfen
}

func revenueFor(inv *domain.Invoice, rate int64, chart string) revenueTarget {
	accounts := revenueByChart[chart]
	switch {
	case inv.Kleinunternehmer && inv.InvoiceDate < smallBusinessExemptFrom:
		return revenueTarget{account: accounts.smallOld}
	case inv.Kleinunternehmer:
		return revenueTarget{account: accounts.smallBusiness}
	case inv.IsReverseCharge:
		return reverseChargeTarget(inv, accounts)
	case rate == 1900:
		return revenueTarget{account: accounts.full}
	case rate == 700:
		return revenueTarget{account: accounts.reduced}
	default:
		// 0 % kann viele Gründe haben, andere Sätze gibt es im Inland nicht.
		return revenueTarget{account: accounts.general, review: true}
	}
}

func reverseChargeTarget(inv *domain.Invoice, accounts revenueAccounts) revenueTarget {
	switch inv.ReversePlace() {
	case domain.ReverseEU:
		vatID := einvoice.NormalizeVatID(inv.CustomerVatID)
		if len(vatID) > datevVatIDLimit {
			vatID = "" // keine gültige USt-IdNr.; das Feld darf nicht abgeschnitten werden
		}
		return revenueTarget{account: accounts.reverseEU, euVatID: vatID}
	case domain.ReverseThirdCountry:
		return revenueTarget{account: accounts.reverseThirdState}
	default:
		return revenueTarget{account: accounts.reverseDomestic}
	}
}
