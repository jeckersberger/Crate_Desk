package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jeckersberger/EquipFlow/pkg/common/einvoice"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// smallInvoiceLimit: bis 250 Euro genügt die Kleinbetragsrechnung (§ 33 UStDV).
const smallInvoiceLimit = 25_000

// Finalize schließt einen Entwurf ab: Nummer, Hash und Firmendaten entstehen in
// einer Transaktion. Danach verweigert auch die Datenbank jede Änderung.
func (s *InvoiceService) Finalize(ctx context.Context, id, tenantID uuid.UUID, authorization string) (*domain.Invoice, error) {
	return s.FinalizeWith(ctx, id, tenantID, FinalizeRequest{}, authorization)
}

// FinalizeRequest enthält Bestätigungen für den Abschluss.
type FinalizeRequest struct {
	// SeparateService bestätigt, dass die Rechnung nicht die Leistung der Abschläge im Projekt betrifft.
	SeparateService bool `json:"separate_service"`
}

// FinalizeWith schließt wie Finalize ab und berücksichtigt die Bestätigungen.
func (s *InvoiceService) FinalizeWith(ctx context.Context, id, tenantID uuid.UUID, req FinalizeRequest, authorization string) (*domain.Invoice, error) {
	draft, err := s.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	if draft.Status != domain.StatusDraft {
		return nil, badRequest("Die Rechnung ist bereits abgeschlossen.")
	}
	issuer, err := s.requireIssuer(ctx, authorization)
	if err != nil {
		return nil, err
	}
	snapshot, err := s.design.forInvoice(ctx, draft, issuer, authorization)
	if err != nil {
		return nil, err
	}
	var inv *domain.Invoice
	changed := false
	err = s.store.InTx(ctx, func(repos domain.Repositories) (err error) {
		if err = repos.Invoices.LockChain(ctx, tenantID); err != nil {
			return err
		}
		if inv, err = lockDraft(ctx, repos, id, tenantID); err != nil {
			return err
		}
		if snapshot != nil && (!sameID(inv.CustomerID, draft.CustomerID) || !sameID(inv.ProjectID, draft.ProjectID)) {
			return conflict("Der Entwurf wurde gerade geändert. Bitte erneut versuchen.")
		}
		items, err := repos.Items.ListByInvoice(ctx, id, tenantID)
		if err != nil {
			return err
		}
		if len(items) == 0 {
			return badRequest("Die Rechnung hat keine Positionen.")
		}
		if err := refuseDoubleBilling(ctx, repos, inv, req.SeparateService); err != nil {
			return err
		}
		original, err := lockCredited(ctx, repos, inv)
		if err != nil {
			return err
		}
		shown := inv.TotalGross
		if err := settleTotals(ctx, repos, inv, items); err != nil {
			return err
		}
		if inv.InvoiceType == domain.InvoiceTypeFinal && inv.TotalGross != shown {
			changed = true
			return conflict(advancesChanged)
		}
		if inv.PerformanceDate == "" {
			inv.PerformanceDate = inv.InvoiceDate
		}
		if err := validateForFinalize(inv, issuer); err != nil {
			return err
		}
		if err := seal(ctx, repos, inv, items, issuer, original, snapshot); err != nil || original == nil {
			return err
		}
		return credit(ctx, repos, original, inv.TotalGross)
	})
	if changed {
		err = errors.Join(err, s.store.InTx(ctx, func(repos domain.Repositories) error {
			draft, err := lockDraft(ctx, repos, id, tenantID)
			if err != nil {
				return err
			}
			return recalculateInvoice(ctx, repos, draft)
		}))
	}
	if err != nil {
		return nil, err
	}
	s.logger.Info().Str("invoice_id", id.String()).Str("number", inv.InvoiceNumber).Msg("invoice finalized")
	return inv, nil
}

func (s *InvoiceService) requireIssuer(ctx context.Context, authorization string) (*domain.Issuer, error) {
	issuer, err := s.company.Current(ctx, authorization)
	if err != nil {
		return nil, err
	}
	if missing := issuerGaps(issuer); len(missing) > 0 {
		return nil, badRequest("In den Firmendaten fehlen: %s (Einstellungen, Firma).", strings.Join(missing, ", "))
	}
	return issuer, nil
}

// issuerGaps nennt Pflichtangaben jeder Rechnung, die in den Firmendaten fehlen.
func issuerGaps(issuer *domain.Issuer) []string {
	var missing []string
	if issuer.Name == "" {
		missing = append(missing, "Firmenname")
	}
	if issuer.Street == "" || issuer.Zip == "" || issuer.City == "" {
		missing = append(missing, "vollständige Anschrift")
	}
	if issuer.TaxNumber == "" && issuer.VatID == "" {
		missing = append(missing, "Steuernummer oder USt-IdNr.")
	}
	return missing
}

func validateForFinalize(inv *domain.Invoice, issuer *domain.Issuer) error {
	if err := validateInvoice(inv); err != nil && inv.InvoiceType != domain.InvoiceTypeReversal {
		return err
	}
	if inv.TotalGross > smallInvoiceLimit && strings.TrimSpace(inv.CustomerAddress) == "" {
		return badRequest("Die Anschrift des Kunden fehlt; über 250 Euro ist sie Pflicht.")
	}
	if chargesVatAsSmallBusiness(inv, issuer) {
		return badRequest("%s", smallBusinessHint)
	}
	if inv.IsReverseCharge && inv.ReversePlace() != domain.ReverseThirdCountry && (inv.CustomerVatID == "" || issuer.VatID == "") {
		return badRequest("Für Reverse Charge müssen die USt-IdNr. des Kunden und der eigenen Firma hinterlegt sein. Nur bei Kunden außerhalb der EU genügt das Land der Anschrift.")
	}
	return nil
}

const smallBusinessHint = "In den Einstellungen gilt die Kleinunternehmerregelung, der Entwurf weist aber Umsatzsteuer aus. Ausgewiesene Steuer wäre ans Finanzamt zu zahlen. Bitte den Entwurf bearbeiten und die Kleinunternehmerregelung ankreuzen oder die Einstellung ändern."

// chargesVatAsSmallBusiness schützt vor unberechtigtem Steuerausweis (§ 14c UStG). Storno und
// Gutschrift folgen der ursprünglichen Rechnung.
func chargesVatAsSmallBusiness(inv *domain.Invoice, issuer *domain.Issuer) bool {
	return issuer.SmallBusiness && inv.TotalVat > 0 && inv.InvoiceType != domain.InvoiceTypeReversal && inv.InvoiceType != domain.InvoiceTypeCreditNote
}

// seal vergibt die Nummer, verkettet den Hash und schreibt den Abschluss fest.
// Voraussetzung: LockChain wurde in derselben Transaktion aufgerufen. original ist
// bei Stornorechnungen die stornierte, bei Gutschriften die korrigierte Rechnung.
func seal(ctx context.Context, repos domain.Repositories, inv *domain.Invoice, items []*domain.InvoiceItem, issuer *domain.Issuer, original *domain.Invoice, snapshot *domain.LayoutSnapshot) error {
	if snapshot != nil {
		if err := repos.Layouts.Freeze(ctx, inv.TenantID, inv.ID, freezeInvoice, snapshot); err != nil {
			return err
		}
	}
	previousHash, lastAt, err := repos.Invoices.GetLastHash(ctx, inv.TenantID)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	if !now.After(lastAt) {
		now = lastAt.Add(time.Microsecond)
	}
	if inv.InvoiceNumber == "" {
		prefix, ok := domain.NumberPrefix(inv.InvoiceType)
		if !ok {
			return badRequest("Unbekannter Rechnungstyp.")
		}
		year := nowBerlin().Year()
		number, err := repos.Sequences.NextNumber(ctx, inv.TenantID, prefix, year)
		if err != nil {
			return err
		}
		inv.InvoiceNumber = fmt.Sprintf("%s-%d-%05d", prefix, year, number)
	}
	inv.Issuer = issuer
	inv.IssuerTaxNumber, inv.IssuerVatID = issuer.TaxNumber, issuer.VatID
	inv.TaxNote = inv.TaxNoteFor(domain.InvoiceVatGroups(inv, items))
	if inv.EInvoiceXML, err = createEInvoice(inv, items, issuer, original); err != nil {
		return err
	}
	inv.PreviousHash = previousHash
	inv.Hash = chainHash(inv, items)
	inv.Status = domain.StatusFinalized
	if inv.InvoiceType == domain.InvoiceTypeFinal && inv.TotalGross == 0 {
		inv.Status = domain.StatusPaid // Die Abschläge decken alles ab, es bleibt nichts offen.
	}
	inv.FinalizedAt = &now
	return repos.Invoices.Update(ctx, inv)
}

// chainHash bildet den Prüfwert aus Nummer, Summen, Vorgänger und Positionen.
func chainHash(inv *domain.Invoice, items []*domain.InvoiceItem) string {
	parts := make([]string, len(items))
	for i, item := range items {
		parts[i] = fmt.Sprintf("%s:%s:%d", item.ID.String(), item.Quantity, item.UnitPrice)
	}
	input := fmt.Sprintf("%s|%d|%d|%d|%s|%s", inv.InvoiceNumber, inv.TotalNet, inv.TotalVat, inv.TotalGross, inv.PreviousHash, strings.Join(parts, "|"))
	if len(inv.Deductions) > 0 {
		// Nur Belege mit Abzügen; ältere Prüfwerte bleiben nachrechenbar.
		raw, _ := json.Marshal(inv.Deductions)
		input += "|" + string(raw)
	}
	if inv.Offered() {
		// Ebenso nur Belege mit Skonto.
		input += fmt.Sprintf("|skonto:%d:%d", inv.CashDiscountPct, inv.CashDiscountDays)
	}
	sum := sha256.Sum256([]byte(input))
	return hex.EncodeToString(sum[:])
}

// AddPaymentRequest bucht einen Zahlungseingang in Cent.
type AddPaymentRequest struct {
	Amount        int64  `json:"amount"`
	PaymentDate   string `json:"payment_date"`
	PaymentMethod string `json:"payment_method"`
	Reference     string `json:"reference"`
	// Discount ist das gewährte Skonto. Zahlung und Abzug müssen die Rechnung zusammen ausgleichen.
	Discount int64 `json:"discount"`
	// bankTransactionID setzt nur der Bankabgleich.
	bankTransactionID *uuid.UUID
}

var paymentMethods = map[string]bool{"bank_transfer": true, "cash": true, "card": true, "paypal": true, "direct_debit": true, "other": true}

// AddPayment erfasst eine Zahlung auf eine offene Rechnung.
func (s *InvoiceService) AddPayment(ctx context.Context, invoiceID, tenantID uuid.UUID, req AddPaymentRequest) (*domain.Payment, error) {
	if req.PaymentMethod == "" {
		req.PaymentMethod = "bank_transfer"
	}
	if req.PaymentDate == "" {
		req.PaymentDate = Today()
	}
	if !paymentMethods[req.PaymentMethod] {
		return nil, badRequest("Die Zahlungsart ist unbekannt.")
	}
	var payment *domain.Payment
	err := s.store.InTx(ctx, func(repos domain.Repositories) error {
		inv, err := repos.Invoices.GetByIDForUpdate(ctx, invoiceID, tenantID)
		if err != nil {
			return err
		}
		payment, err = recordPayment(ctx, repos, inv, req)
		return err
	})
	if err != nil {
		return nil, err
	}
	return payment, nil
}

// recordPayment bucht auf eine bereits gesperrte Rechnung.
func recordPayment(ctx context.Context, repos domain.Repositories, inv *domain.Invoice, req AddPaymentRequest) (*domain.Payment, error) {
	if req.Amount <= 0 {
		return nil, badRequest("Der Betrag muss größer als 0 sein.")
	}
	if err := validateDate("Das Zahlungsdatum", req.PaymentDate, true); err != nil {
		return nil, err
	}
	if req.PaymentDate > Today() {
		return nil, badRequest("Das Zahlungsdatum darf nicht in der Zukunft liegen.")
	}
	if err := validateLength("Der Verwendungszweck", req.Reference, maxShortLength); err != nil {
		return nil, err
	}
	if !inv.IsOpen() {
		return nil, badRequest("Auf diese Rechnung kann keine Zahlung gebucht werden.")
	}
	if req.Amount > inv.Remaining() {
		return nil, badRequest("Der Betrag übersteigt den offenen Betrag von %s.", centsToEur(inv.Remaining()))
	}
	discountVat, err := grantDiscount(ctx, repos, inv, req)
	if err != nil {
		return nil, err
	}
	payment := &domain.Payment{ID: uuid.New(), TenantID: inv.TenantID, InvoiceID: inv.ID, Amount: req.Amount, Discount: req.Discount, DiscountVat: discountVat,
		PaymentDate: req.PaymentDate, PaymentMethod: req.PaymentMethod, Reference: req.Reference, BankTransactionID: req.bankTransactionID}
	if err := repos.Payments.Create(ctx, payment); err != nil {
		return nil, err
	}
	inv.AmountPaid += req.Amount
	inv.AmountDiscounted += req.Discount
	inv.Status = domain.StatusPartialPaid
	if inv.Remaining() <= 0 {
		inv.Status = domain.StatusPaid
	}
	return payment, repos.Invoices.UpdatePaid(ctx, inv)
}

// grantDiscount prüft gewährtes Skonto und liefert die Umsatzsteuer darin. Die Frist prüft es
// nicht: Eine verspätete Zahlung mit Abzug anzunehmen, ist eine Entscheidung der Firma.
func grantDiscount(ctx context.Context, repos domain.Repositories, inv *domain.Invoice, req AddPaymentRequest) (int64, error) {
	possible := inv.CashDiscountAmount()
	switch {
	case req.Discount == 0:
		return 0, nil
	case req.Discount < 0 || possible == 0:
		return 0, badRequest("Für diese Rechnung ist kein Skonto vereinbart.")
	case req.Discount > possible:
		return 0, badRequest("Vereinbart sind höchstens %s Skonto.", centsToEur(possible))
	case req.Amount+req.Discount != inv.Remaining():
		return 0, badRequest("Skonto gibt es nur, wenn die Rechnung damit ausgeglichen ist. Zahlung und Skonto müssen zusammen %s ergeben.", centsToEur(inv.Remaining()))
	}
	items, err := repos.Items.ListByInvoice(ctx, inv.ID, inv.TenantID)
	if err != nil {
		return 0, err
	}
	return domain.SumVat(domain.DiscountGroups(req.Discount, domain.InvoiceVatGroups(inv, items))), nil
}

// ListPayments liefert die Zahlungen einer vorhandenen Rechnung der Firma.
func (s *InvoiceService) ListPayments(ctx context.Context, invoiceID, tenantID uuid.UUID) ([]*domain.Payment, error) {
	repos := s.store.Repos()
	if _, err := repos.Invoices.GetByID(ctx, invoiceID, tenantID); err != nil {
		return nil, err
	}
	return repos.Payments.ListByInvoice(ctx, invoiceID, tenantID)
}

// RenderPDF erzeugt das Dokument; abgeschlossene Rechnungen nutzen die
// gespeicherten Firmendaten und bleiben dadurch inhaltlich gleich.
func (s *InvoiceService) RenderPDF(ctx context.Context, id, tenantID uuid.UUID, authorization string) (*domain.Invoice, []byte, error) {
	inv, err := s.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, nil, err
	}
	raw, err := renderInvoice(ctx, s.store.Repos(), s.company, s.design, inv, authorization)
	return inv, raw, err
}

// corrected liefert bei Storno und Gutschrift die Rechnung, auf die sich der Beleg bezieht.
func corrected(ctx context.Context, repos domain.Repositories, inv *domain.Invoice) (*domain.Invoice, error) {
	if inv.OriginalInvoiceID == nil || inv.InvoiceType != domain.InvoiceTypeReversal && inv.InvoiceType != domain.InvoiceTypeCreditNote {
		return nil, nil
	}
	return repos.Invoices.GetByID(ctx, *inv.OriginalInvoiceID, inv.TenantID)
}

func renderInvoice(ctx context.Context, repos domain.Repositories, company CompanyProvider, design *Designer, inv *domain.Invoice, authorization string) ([]byte, error) {
	items, err := repos.Items.ListByInvoice(ctx, inv.ID, inv.TenantID)
	if err != nil {
		return nil, err
	}
	issuer := inv.Issuer
	if issuer == nil {
		if issuer, err = company.Current(ctx, authorization); err != nil {
			return nil, err
		}
	}
	data := InvoicePDFData{Invoice: inv, Items: items, Company: *issuer}
	original, err := corrected(ctx, repos, inv)
	if err != nil {
		return nil, err
	}
	if original != nil {
		data.OriginalNumber, data.OriginalDate = original.InvoiceNumber, original.InvoiceDate
	}
	snapshot, err := repos.Layouts.Frozen(ctx, inv.TenantID, inv.ID)
	if err != nil {
		return nil, err
	}
	if snapshot == nil && inv.Status == domain.StatusDraft && design != nil {
		if snapshot, err = design.resolve(ctx, invoiceDesign(inv, issuer, authorization, false)); err != nil {
			return nil, err
		}
	}
	var xml []byte
	if inv.EInvoiceFormat == einvoice.FormatZUGFeRD && inv.Status != domain.StatusDraft {
		if xml, err = repos.Invoices.EInvoiceXML(ctx, inv.ID, inv.TenantID); err != nil {
			return nil, err
		}
	}
	if snapshot != nil {
		return designedInvoice(data, snapshot, xml)
	}
	// Rechnungen aus der Zeit vor der eigenen Gestaltung behalten ihr Aussehen.
	if xml != nil {
		return renderArchive(data, xml)
	}
	var buffer bytes.Buffer
	if err := GenerateInvoicePDF(&buffer, data); err != nil {
		return nil, fmt.Errorf("render invoice pdf: %w", err)
	}
	return buffer.Bytes(), nil
}

// SendEmail verschickt eine abgeschlossene Rechnung als PDF und merkt den Versand vor.
func (s *InvoiceService) SendEmail(ctx context.Context, id, tenantID uuid.UUID, authorization string) (*domain.Invoice, error) {
	inv, err := s.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	if !inv.CanDeliver() {
		return nil, conflict("Nur abgeschlossene, nicht stornierte Rechnungen können versendet werden.")
	}
	if inv.CustomerEmail == "" {
		return nil, badRequest("Beim Kunden ist keine E-Mail-Adresse hinterlegt.")
	}
	raw, err := renderInvoice(ctx, s.store.Repos(), s.company, s.design, inv, authorization)
	if err != nil {
		return nil, err
	}
	issuer := inv.Issuer
	if issuer == nil {
		if issuer, err = s.company.Current(ctx, authorization); err != nil {
			return nil, err
		}
	}
	html, err := RenderInvoiceEmailHTML(inv, issuer.Name)
	if err != nil {
		return nil, err
	}
	attachments := []Attachment{{Filename: inv.InvoiceNumber + ".pdf", Data: raw}}
	if inv.EInvoiceFormat == einvoice.FormatXRechnung {
		// Bei der XRechnung ist das XML die Rechnung und muss mit.
		xml, err := s.store.Repos().Invoices.EInvoiceXML(ctx, id, tenantID)
		if err != nil {
			return nil, err
		}
		attachments = append([]Attachment{{Filename: inv.InvoiceNumber + ".xml", MimeType: "application/xml", Data: xml}}, attachments...)
	}
	err = s.mailer.Send(ctx, authorization, Mail{
		To: inv.CustomerEmail, Subject: fmt.Sprintf("%s %s - %s", inLanguage(inv.Language).say(invoiceTitle(inv.InvoiceType)), inv.InvoiceNumber, issuer.Name), HTML: html,
		Attachments: attachments,
	})
	if err != nil {
		return nil, err
	}
	return s.MarkSent(ctx, id, tenantID)
}

// MarkSent merkt den Versand auf anderem Weg vor, etwa per Post.
func (s *InvoiceService) MarkSent(ctx context.Context, id, tenantID uuid.UUID) (*domain.Invoice, error) {
	inv, err := s.GetByID(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	if !inv.CanDeliver() {
		return nil, conflict("Nur abgeschlossene, nicht stornierte Rechnungen können als versendet markiert werden.")
	}
	if err := s.store.Repos().Invoices.MarkSent(ctx, id, tenantID); err != nil {
		return nil, err
	}
	return s.GetByID(ctx, id, tenantID)
}
