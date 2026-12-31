package domain

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
)

// IncomingInvoice ist eine empfangene E-Rechnung mit ihrer Originaldatei.
type IncomingInvoice struct {
	ID         uuid.UUID          `json:"id"`
	TenantID   uuid.UUID          `json:"-"`
	FileName   string             `json:"file_name"`
	FileSize   int                `json:"file_size"`
	MimeType   string             `json:"mime_type"`
	Number     string             `json:"number"`
	Seller     string             `json:"seller"`
	IssueDate  string             `json:"issue_date"`
	DueDate    string             `json:"due_date"`
	Gross      int64              `json:"gross"`
	Currency   string             `json:"currency"`
	TypeCode   string             `json:"type_code"`
	ExpenseIDs []uuid.UUID        `json:"expense_ids"`
	CreatedAt  time.Time          `json:"created_at"`
	CreatedBy  *uuid.UUID         `json:"-"`
	SHA256     string             `json:"-"`
	Content    []byte             `json:"-"`
	Document   *einvoice.Document `json:"document,omitempty"`
	// Warnings, Blocked und Duplicates gibt es nur in der Einzelansicht.
	Warnings   []string `json:"warnings,omitempty" translate:"true"`
	Blocked    string   `json:"blocked,omitempty"`
	Duplicates int      `json:"duplicates,omitempty"`
}

// IncomingInvoiceRepository speichert empfangene E-Rechnungen.
type IncomingInvoiceRepository interface {
	// Create meldet einen Konflikt, wenn dieselbe Datei schon vorhanden ist.
	Create(ctx context.Context, invoice *IncomingInvoice) error
	List(ctx context.Context, tenantID uuid.UUID, page, perPage int) ([]*IncomingInvoice, int64, error)
	GetByID(ctx context.Context, id, tenantID uuid.UUID) (*IncomingInvoice, error)
	GetContent(ctx context.Context, id, tenantID uuid.UUID) (*IncomingInvoice, error)
	// Adopt legt alle Ausgaben samt Originaldatei als Beleg in einem Schritt an.
	Adopt(ctx context.Context, id, tenantID uuid.UUID, expenses []*Expense) error
	// Delete entfernt die Datei, solange es keine Ausgabe dazu gibt.
	Delete(ctx context.Context, id, tenantID uuid.UUID) error
}

// AdoptBlocker nennt den Grund, warum aus der Rechnung keine Ausgabe werden kann.
func AdoptBlocker(d *einvoice.Document) string {
	var sum int64
	for _, tax := range d.Taxes {
		sum += tax.Basis + tax.Amount
		if tax.Basis+tax.Amount < 0 {
			return "Rechnungen mit negativen Steuerbeträgen können nicht als Ausgabe übernommen werden."
		}
	}
	switch {
	case d.Currency != "EUR":
		return "Ausgaben werden in Euro erfasst; diese Rechnung lautet auf " + d.Currency + "."
	case d.TypeCode == einvoice.TypeCreditNote || d.Totals.Gross <= 0:
		return "Gutschriften und Stornorechnungen können nicht als Ausgabe übernommen werden. Bitte die ursprüngliche Ausgabe korrigieren."
	case sum != d.Totals.Gross:
		return "Die Steueraufschlüsselung ergibt nicht den Rechnungsbetrag. Bitte beim Rechnungssteller nachfragen."
	}
	return ""
}

var incomingPayments = map[string]string{
	"10": "cash", "48": "card", "54": "card", "55": "card", "49": "direct_debit", "59": "direct_debit", "30": "bank_transfer", "31": "bank_transfer", "58": "bank_transfer",
}

// ExpensesFrom bildet je Steuersatz eine Ausgabe. Brutto ist Netto plus Steuer der
// Aufschlüsselung, damit die Summe aller Ausgaben genau der Rechnung entspricht.
func ExpensesFrom(d *einvoice.Document) []*Expense {
	expenses := []*Expense{}
	for _, tax := range d.Taxes {
		if tax.Basis+tax.Amount == 0 {
			continue
		}
		e := &Expense{
			ExpenseType: TypeInvoice, Description: strings.TrimSpace("Rechnung " + d.Number + " von " + d.Seller.Name), Amount: tax.Basis + tax.Amount,
			VATRate: int(tax.Rate), Currency: "EUR", ExpenseDate: d.IssueDate, DueDate: d.DueDate, PaymentMethod: incomingPayments[d.Payment.Code],
			ReceiptNumber: d.Number, Vendor: d.Seller.Name, VendorVATID: compact(d.Seller.VatID), VendorIBAN: compact(d.Payment.IBAN), Status: StatusPending,
		}
		if e.PaymentMethod == "" {
			e.PaymentMethod = "other"
		}
		notes := []string{"Übernommen aus E-Rechnung."}
		if tax.Reason != "" {
			notes = append(notes, tax.Reason)
		}
		if tax.Category == einvoice.TaxReverseCharge {
			notes = append(notes, "Reverse Charge: Die Umsatzsteuer ist selbst anzumelden.")
		}
		if e.VendorIBAN != "" && !ibanPattern.MatchString(e.VendorIBAN) {
			notes, e.VendorIBAN = append(notes, "Kontonummer laut Rechnung: "+d.Payment.IBAN), ""
		}
		if e.VendorVATID != "" && !vatIDPattern.MatchString(e.VendorVATID) {
			notes, e.VendorVATID = append(notes, "USt-IdNr. laut Rechnung: "+d.Seller.VatID), ""
		}
		if d.Totals.Payable != d.Totals.Gross {
			notes = append(notes, fmt.Sprintf("Rechnungsbetrag %s EUR, davon noch zu zahlen %s EUR.", germanAmount(d.Totals.Gross), germanAmount(d.Totals.Payable)))
		}
		if e.CalculateTax(); e.VATAmount != tax.Amount {
			notes = append(notes, fmt.Sprintf("Umsatzsteuer laut Rechnung: %s EUR.", germanAmount(tax.Amount)))
		}
		e.Notes = strings.Join(notes, "\n")
		expenses = append(expenses, e)
	}
	if len(expenses) > 1 {
		for _, e := range expenses {
			e.Description += fmt.Sprintf(" (%s %% USt.)", strings.TrimSuffix(strings.TrimRight(germanAmount(int64(e.VATRate)), "0"), ","))
		}
	}
	return expenses
}

func germanAmount(cents int64) string { return strings.Replace(einvoice.Decimal(cents), ".", ",", 1) }
