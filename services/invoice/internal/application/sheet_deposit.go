package application

import "github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"

var depositTitles = map[string]string{
	domain.DepositReceived: "Quittung über eine Kaution", domain.DepositReturned: "Quittung über die Rückgabe einer Kaution",
	domain.DepositRetained: "Abrechnung einer Kaution", domain.DepositOffset: "Abrechnung einer Kaution",
}

var paymentMethodLabels = map[string]string{"bank_transfer": "Überweisung", "cash": "Bar", "card": "Karte", "paypal": "PayPal", "direct_debit": "Lastschrift", "other": "Sonstige"}

// depositSheet quittiert die letzte der übergebenen Bewegungen und zeigt den Stand danach.
func depositSheet(head documentHead, deposit *domain.Deposit, movements []*domain.DepositMovement) *sheet {
	w, last := inLanguage(deposit.Language), movements[len(movements)-1]
	head.Customer, head.Address, head.words = deposit.CustomerName, deposit.CustomerAddress, w
	s := head.sheet(depositTitles[last.Kind])
	s.facts = append(s.facts, [2]string{"Buchungsdatum", w.date(last.Date)})
	if last.Method != "" {
		s.facts = append(s.facts, [2]string{"Zahlungsart", w.say(paymentMethodLabels[last.Method])})
	}
	amount := w.money(last.Amount)
	switch last.Kind {
	case domain.DepositReceived:
		s.intro = []string{w.sayf("Wir haben von Ihnen %s als Kaution erhalten.", amount)}
		s.signature = []string{w.say("Erhalten: Ort, Datum, Unterschrift")}
	case domain.DepositReturned:
		s.intro = []string{w.sayf("Wir haben Ihnen %s aus der Kaution zurückgezahlt.", amount)}
		s.signature = []string{w.say("Erhalten: Ort, Datum, Unterschrift des Kunden")}
	case domain.DepositRetained:
		s.intro = []string{w.sayf("Wir haben %s aus der Kaution einbehalten.", amount) + "\n" + w.sayf("Grund: %s", last.Reason)}
	case domain.DepositOffset:
		s.intro = []string{w.sayf("Wir haben %s aus der Kaution mit der Rechnung %s verrechnet.", amount, last.InvoiceNumber)}
	}
	if last.Reason != "" && last.Kind != domain.DepositRetained {
		s.intro = append(s.intro, w.sayf("Vermerk: %s", last.Reason))
	}
	sums := map[string]int64{}
	for _, movement := range movements {
		if !movement.Reversed && movement.ReversesMovementID == nil {
			sums[movement.Kind] += movement.Amount
		}
	}
	add := func(label string, cents int64, bold bool) {
		s.demand = append(s.demand, piece{w.say(label), w.money(cents), bold})
	}
	add("Vereinbarte Kaution", deposit.Amount, false)
	add("Insgesamt erhalten", sums[domain.DepositReceived], false)
	for _, row := range []struct{ kind, label string }{{domain.DepositOffset, "Mit Rechnungen verrechnet"}, {domain.DepositRetained, "Einbehalten"}, {domain.DepositReturned, "Zurückgezahlt"}} {
		if sums[row.kind] > 0 {
			add(row.label, -sums[row.kind], false)
		}
	}
	add("Verbleibende Kaution", sums[domain.DepositReceived]-sums[domain.DepositReturned]-sums[domain.DepositRetained]-sums[domain.DepositOffset], true)
	s.notes = []string{w.say("Die Kaution ist eine Sicherheit und kein Entgelt. Dieser Beleg ist keine Rechnung.")}
	s.extra["betrag"] = amount
	return s
}

// depositTerms steht auf Angebot und Auftragsbestätigung, wenn eine Kaution verlangt wird.
func depositTerms(w wording, q *domain.Quote) string {
	if q.Deposit <= 0 {
		return ""
	}
	return w.sayf("Vor der Übergabe ist eine Kaution von %s zu hinterlegen. Sie ist im Gesamtbetrag nicht enthalten und wird nach vollständiger und unbeschädigter Rückgabe erstattet.", w.money(q.Deposit))
}

func exampleDeposit(w wording) *domain.Deposit {
	return &domain.Deposit{CustomerName: sampleCustomer, CustomerAddress: sampleAddress, Language: w.code, Amount: 50000,
		Movements: []*domain.DepositMovement{{Kind: domain.DepositReceived, Amount: 50000, Date: Today(), Method: "cash"}}}
}
