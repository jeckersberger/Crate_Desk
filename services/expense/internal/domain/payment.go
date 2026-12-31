package domain

import (
	"time"
	_ "time/tzdata" // Das Laufzeitbild enthält keine Zeitzonen.
)

// Today ist das heutige Datum in Deutschland (JJJJ-MM-TT).
func Today() string {
	now := time.Now()
	if berlin, err := time.LoadLocation("Europe/Berlin"); err == nil {
		now = now.In(berlin)
	}
	return now.Format(dateLayout)
}

// checkPaidDate lässt nur Zahlungen zu, die schon stattgefunden haben.
func checkPaidDate(value string) error {
	switch {
	case !ValidDate(value):
		return Invalid("Bitte ein gültiges Zahlungsdatum angeben.")
	case value > Today():
		return Invalid("Das Zahlungsdatum darf nicht in der Zukunft liegen.")
	}
	return nil
}

// MarkPaid trägt den Zahltag eines freigegebenen Belegs nach. Das geht genau einmal;
// ein falscher Zahltag wird wie jeder andere Fehler durch Storno berichtigt.
func (e *Expense) MarkPaid(date string) error {
	if e.Status != StatusApproved {
		return Conflict("Der Zahltag wird bei offenen Belegen über Bearbeiten eingetragen.")
	}
	if e.PaidDate != "" {
		return Conflict("Der Zahltag ist bereits festgeschrieben. Bitte den Beleg stornieren und neu erfassen.")
	}
	if err := checkPaidDate(date); err != nil {
		return err
	}
	e.PaidDate = date
	return nil
}

// TaxYear enthält die Ausgaben für die Einnahmen-Überschuss-Rechnung eines Jahres.
type TaxYear struct {
	Year int `json:"year"`
	// Paid sind die freigegebenen, in diesem Jahr bezahlten Belege.
	Paid []*Expense `json:"paid"`
	// Open sind Belege, die noch nicht zählen, weil Freigabe oder Zahltag fehlt.
	Open []*Expense `json:"open"`
}
