package domain

import "slices"

// reviewable sind die Felder, die aus einem Beleg gelesen und als unsicher gekennzeichnet werden können.
var reviewable = []string{"vendor", "amount", "vat_rate", "expense_date", "due_date", "payment_method", "receipt_number", "vendor_vat_id", "vendor_iban"}

// normalizeReview ordnet die noch zu prüfenden Felder und lehnt unbekannte ab.
func (e *Expense) normalizeReview() error {
	open := make([]string, 0, len(e.ReviewFields))
	for _, field := range e.ReviewFields {
		if !slices.Contains(reviewable, field) {
			return Invalid("Unbekanntes Feld in der Prüfliste.")
		}
	}
	for _, field := range reviewable {
		if slices.Contains(e.ReviewFields, field) {
			open = append(open, field)
		}
	}
	e.ReviewFields = open
	return nil
}

// checkReviewed verhindert, dass ungeprüfte Angaben festgeschrieben werden.
func (e *Expense) checkReviewed() error {
	if len(e.ReviewFields) > 0 {
		return Conflict("Einige Angaben wurden unsicher aus dem Beleg gelesen. Bitte zuerst mit dem Beleg vergleichen und bestätigen.")
	}
	return nil
}
