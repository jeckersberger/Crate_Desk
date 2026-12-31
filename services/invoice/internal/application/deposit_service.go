package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

const depositPrefix = "KQ"

// CreateDepositRequest vereinbart die Kaution zu einem Projekt; Kunde und Name liefert das Projekt.
type CreateDepositRequest struct {
	ProjectID uuid.UUID `json:"project_id"`
	Amount    int64     `json:"amount"`
	Note      string    `json:"note"`
}

// UpdateDepositRequest ändert die Vereinbarung.
type UpdateDepositRequest struct {
	Amount *int64  `json:"amount"`
	Note   *string `json:"note"`
}

// DepositMovementRequest bucht eine Bewegung. Method gilt für Geldbewegungen, Reason beim
// Einbehalt und InvoiceID bei der Verrechnung.
type DepositMovementRequest struct {
	Kind      string     `json:"kind"`
	Amount    int64      `json:"amount"`
	Date      string     `json:"date"`
	Method    string     `json:"method"`
	Reason    string     `json:"reason"`
	InvoiceID *uuid.UUID `json:"invoice_id"`
}

// DepositService verwaltet Kautionen getrennt von Umsatz und Rechnungen.
type DepositService struct {
	store   domain.Store
	company CompanyProvider
	design  *Designer
	logger  zerolog.Logger
}

// NewDepositService erzeugt den Dienst.
func NewDepositService(store domain.Store, company CompanyProvider, design *Designer, logger zerolog.Logger) *DepositService {
	return &DepositService{store: store, company: company, design: design, logger: logger.With().Str("service", "deposit").Logger()}
}

func validateDeposit(amount int64, note string) error {
	if amount < 1 || amount > maxUnitPrice {
		return badRequest("Die Kaution muss größer als 0 und höchstens 10 Mio. Euro sein.")
	}
	return validateLength("Die Notiz", note, maxShortLength)
}

// Create vereinbart eine Kaution. Je Projekt gibt es eine; weitere Zahlungen sind Bewegungen.
func (s *DepositService) Create(ctx context.Context, tenantID, userID uuid.UUID, req CreateDepositRequest, authorization string) (*domain.Deposit, error) {
	req.Note = strings.TrimSpace(req.Note)
	if err := validateDeposit(req.Amount, req.Note); err != nil {
		return nil, err
	}
	project, err := s.design.details.Project(ctx, authorization, req.ProjectID)
	if err != nil {
		return nil, err
	}
	if project == nil {
		return nil, apperrors.Wrap(apperrors.ErrNotFound, "Das Projekt wurde nicht gefunden.")
	}
	if project.CustomerID == nil {
		return nil, badRequest("Dem Projekt ist noch kein Kunde zugeordnet.")
	}
	customer, err := s.design.details.Customer(ctx, authorization, *project.CustomerID)
	if err != nil {
		return nil, err
	}
	if customer == nil || strings.TrimSpace(customer.Name) == "" {
		return nil, badRequest("Der Kunde des Projekts wurde nicht gefunden.")
	}
	language := customer.Language
	if !validLanguage(language) {
		language = germanCode
	}
	deposit := &domain.Deposit{ID: uuid.New(), TenantID: tenantID, ProjectID: req.ProjectID, ProjectName: project.Name, CustomerID: project.CustomerID, CustomerName: customer.Name,
		CustomerAddress: customer.BillingAddress, Language: language, Amount: req.Amount, Note: req.Note, CreatedBy: userID, Movements: []*domain.DepositMovement{}}
	if err = s.store.Repos().Deposits.Create(ctx, deposit); isConflict(err) {
		return nil, conflict("Zu diesem Projekt ist bereits eine Kaution vereinbart. Bitte den Betrag dort ändern.")
	}
	deposit.Settle()
	return deposit, err
}

// List liefert eine Seite der Kautionen samt Bewegungen.
func (s *DepositService) List(ctx context.Context, tenantID uuid.UUID, filter domain.DepositFilter) ([]*domain.Deposit, int64, error) {
	return s.store.Repos().Deposits.List(ctx, tenantID, filter)
}

// Summary liefert, was gerade verwahrt wird und was noch fehlt.
func (s *DepositService) Summary(ctx context.Context, tenantID uuid.UUID) (*domain.DepositSummary, error) {
	return s.store.Repos().Deposits.Summary(ctx, tenantID)
}

// Retained liefert einbehaltene Beträge eines Zeitraums für die Jahresübersicht.
func (s *DepositService) Retained(ctx context.Context, tenantID uuid.UUID, from, to string) ([]*domain.RetainedDeposit, error) {
	if err := validatePeriod(from, to); err != nil {
		return nil, err
	}
	return s.store.Repos().Deposits.Retained(ctx, tenantID, from, to)
}

// Update ändert Betrag oder Notiz; unter das bereits Erhaltene geht der Betrag nicht.
func (s *DepositService) Update(ctx context.Context, id, tenantID uuid.UUID, req UpdateDepositRequest) (*domain.Deposit, error) {
	return s.change(ctx, id, tenantID, func(repos domain.Repositories, deposit *domain.Deposit) error {
		pick(&deposit.Amount, req.Amount)
		pick(&deposit.Note, req.Note)
		deposit.Note = strings.TrimSpace(deposit.Note)
		if err := validateDeposit(deposit.Amount, deposit.Note); err != nil {
			return err
		}
		if deposit.Amount < deposit.Received {
			return badRequest("Es sind bereits %s eingegangen. Der vereinbarte Betrag darf nicht darunter liegen.", centsToEur(deposit.Received))
		}
		return repos.Deposits.Update(ctx, deposit)
	})
}

// Delete entfernt eine Vereinbarung, zu der noch kein Geld geflossen ist.
func (s *DepositService) Delete(ctx context.Context, id, tenantID uuid.UUID) error {
	return s.store.InTx(ctx, func(repos domain.Repositories) error {
		deposit, err := repos.Deposits.Lock(ctx, id, tenantID)
		if err != nil {
			return err
		}
		if len(deposit.Movements) > 0 {
			return conflict("Zu dieser Kaution gibt es bereits Buchungen. Sie kann nicht gelöscht werden.")
		}
		return repos.Deposits.Delete(ctx, id, tenantID)
	})
}

// change ändert eine gesperrte Kaution und liefert den Stand danach.
func (s *DepositService) change(ctx context.Context, id, tenantID uuid.UUID, fn func(domain.Repositories, *domain.Deposit) error) (*domain.Deposit, error) {
	var deposit *domain.Deposit
	err := s.store.InTx(ctx, func(repos domain.Repositories) (err error) {
		if deposit, err = repos.Deposits.Lock(ctx, id, tenantID); err != nil {
			return err
		}
		if err = fn(repos, deposit); err != nil {
			return err
		}
		deposit, err = repos.Deposits.Get(ctx, id, tenantID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return deposit, nil
}

func (r *DepositMovementRequest) normalize() error {
	r.Reason = strings.TrimSpace(r.Reason)
	if r.Date == "" {
		r.Date = Today()
	}
	if r.Amount <= 0 {
		return badRequest("Der Betrag muss größer als 0 sein.")
	}
	if err := validateDate("Das Datum", r.Date, true); err != nil {
		return err
	}
	if r.Date > Today() {
		return badRequest("Das Datum darf nicht in der Zukunft liegen.")
	}
	if err := validateLength("Der Grund", r.Reason, maxShortLength); err != nil {
		return err
	}
	switch r.Kind {
	case domain.DepositReceived, domain.DepositReturned:
		if !paymentMethods[r.Method] {
			return badRequest("Die Zahlungsart ist unbekannt.")
		}
	case domain.DepositRetained:
		r.Method = ""
		if r.Reason == "" {
			return badRequest("Bitte den Grund für den Einbehalt angeben.")
		}
	case domain.DepositOffset:
		r.Method = ""
		if r.InvoiceID == nil {
			return badRequest("Bitte die Rechnung auswählen, mit der verrechnet wird.")
		}
	default:
		return badRequest("Die Art der Buchung ist unbekannt.")
	}
	if r.Kind != domain.DepositOffset {
		r.InvoiceID = nil
	}
	return nil
}

// Move bucht Eingang, Rückzahlung, Einbehalt oder Verrechnung.
func (s *DepositService) Move(ctx context.Context, id, tenantID, userID uuid.UUID, req DepositMovementRequest) (*domain.Deposit, error) {
	if err := req.normalize(); err != nil {
		return nil, err
	}
	return s.change(ctx, id, tenantID, func(repos domain.Repositories, deposit *domain.Deposit) error {
		if req.Kind == domain.DepositReceived {
			if missing := deposit.Amount - deposit.Received; req.Amount > missing {
				return badRequest("Von der vereinbarten Kaution fehlen nur noch %s. Bei einer höheren Kaution bitte zuerst den vereinbarten Betrag ändern.", centsToEur(missing))
			}
		} else {
			if req.Amount > deposit.Held {
				return badRequest("Verwahrt sind nur noch %s.", centsToEur(max(0, deposit.Held)))
			}
			if first := firstReceipt(deposit); req.Date < first {
				return badRequest("Das Datum darf nicht vor dem Eingang der Kaution liegen.")
			}
		}
		movement := &domain.DepositMovement{ID: uuid.New(), TenantID: tenantID, DepositID: id, Kind: req.Kind, Amount: req.Amount, Date: req.Date, Method: req.Method, Reason: req.Reason,
			InvoiceID: req.InvoiceID, CreatedBy: userID}
		if req.Kind == domain.DepositOffset {
			payment, err := offsetInvoice(ctx, repos, deposit, req)
			if err != nil {
				return err
			}
			movement.PaymentID = &payment.ID
		}
		return repos.Deposits.AddMovement(ctx, movement)
	})
}

func firstReceipt(deposit *domain.Deposit) string {
	first := ""
	for _, movement := range deposit.Movements {
		if movement.Kind == domain.DepositReceived && movement.Amount > 0 && !movement.Reversed && (first == "" || movement.Date < first) {
			first = movement.Date
		}
	}
	return first
}

// offsetInvoice bezahlt die Rechnung aus der Kaution. Ab jetzt ist der Betrag eine Einnahme.
func offsetInvoice(ctx context.Context, repos domain.Repositories, deposit *domain.Deposit, req DepositMovementRequest) (*domain.Payment, error) {
	inv, err := repos.Invoices.GetByIDForUpdate(ctx, *req.InvoiceID, deposit.TenantID)
	if err != nil {
		return nil, err
	}
	sameProject := inv.ProjectID != nil && *inv.ProjectID == deposit.ProjectID
	if !sameProject && (deposit.CustomerID == nil || !sameID(inv.CustomerID, deposit.CustomerID)) {
		return nil, badRequest("Verrechnen lässt sich nur mit Rechnungen zu diesem Projekt oder Kunden.")
	}
	return recordPayment(ctx, repos, inv, AddPaymentRequest{Amount: req.Amount, PaymentDate: req.Date, PaymentMethod: domain.PaymentMethodDeposit, Reference: "Verrechnung der Kaution"})
}

// Reverse nimmt eine Bewegung durch eine Gegenbuchung zurück. Bei einer Verrechnung wird
// auch die Zahlung auf der Rechnung zurückgenommen.
func (s *DepositService) Reverse(ctx context.Context, id, movementID, tenantID, userID uuid.UUID, reason string) (*domain.Deposit, error) {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return nil, badRequest("Bitte einen Grund angeben.")
	}
	if err := validateLength("Der Grund", reason, maxShortLength); err != nil {
		return nil, err
	}
	return s.change(ctx, id, tenantID, func(repos domain.Repositories, deposit *domain.Deposit) error {
		movement, _ := findMovement(deposit, movementID)
		switch {
		case movement == nil:
			return apperrors.ErrNotFound
		case movement.ReversesMovementID != nil:
			return conflict("Eine Gegenbuchung kann nicht storniert werden. Bitte neu buchen.")
		case movement.Reversed:
			return conflict("Diese Buchung wurde bereits storniert.")
		case movement.Kind == domain.DepositReceived && movement.Amount > deposit.Held:
			return conflict("Von diesem Eingang wurde schon etwas zurückgezahlt, einbehalten oder verrechnet. Bitte zuerst diese Buchungen stornieren.")
		}
		counter := &domain.DepositMovement{ID: uuid.New(), TenantID: tenantID, DepositID: id, Kind: movement.Kind, Amount: -movement.Amount, Date: movement.Date, Method: movement.Method, Reason: reason,
			InvoiceID: movement.InvoiceID, ReversesMovementID: &movement.ID, CreatedBy: userID}
		if movement.Kind == domain.DepositOffset {
			payment, err := reversePayment(ctx, repos, *movement.InvoiceID, *movement.PaymentID, tenantID, reason, Today())
			if err != nil {
				return err
			}
			counter.PaymentID, counter.Date = &payment.ID, payment.PaymentDate
		}
		return repos.Deposits.AddMovement(ctx, counter)
	})
}

func findMovement(deposit *domain.Deposit, id uuid.UUID) (*domain.DepositMovement, int) {
	for i, movement := range deposit.Movements {
		if movement.ID == id {
			return movement, i
		}
	}
	return nil, -1
}

// Receipt liefert die Quittung zu einer Buchung. Beim ersten Abruf entsteht sie mit eigener
// Nummer, danach kommt immer dasselbe Dokument.
func (s *DepositService) Receipt(ctx context.Context, id, movementID, tenantID uuid.UUID, authorization string) (*domain.DepositReceipt, error) {
	repos := s.store.Repos()
	deposit, err := repos.Deposits.Get(ctx, id, tenantID)
	if err != nil {
		return nil, err
	}
	movement, at := findMovement(deposit, movementID)
	if movement == nil {
		return nil, apperrors.ErrNotFound
	}
	if stored, err := repos.Deposits.Receipt(ctx, movementID, tenantID); err != nil || stored != nil {
		return stored, err
	}
	if movement.Reversed || movement.ReversesMovementID != nil {
		return nil, conflict("Zu einer stornierten Buchung gibt es keine Quittung.")
	}
	issuer, err := s.company.Current(ctx, authorization)
	if err != nil {
		return nil, err
	}
	if issuer.Name == "" || issuer.Street == "" || issuer.Zip == "" || issuer.City == "" {
		return nil, badRequest("In den Firmendaten fehlen Name oder Anschrift (Einstellungen, Firma).")
	}
	snapshot, err := s.design.resolve(ctx, designRequest{kind: domain.LayoutDeposit, tenantID: tenantID, documentID: movementID, customerID: deposit.CustomerID, projectID: &deposit.ProjectID,
		language: deposit.Language, authorization: authorization, fallback: issuerContact(issuer), final: true, current: true})
	if err != nil {
		return nil, err
	}
	receipt, year := &domain.DepositReceipt{MovementID: movementID, TenantID: tenantID}, nowBerlin().Year()
	err = s.store.InTx(ctx, func(repos domain.Repositories) error {
		// Unter der Sperre entsteht auch bei zwei gleichzeitigen Abrufen nur eine Quittung.
		if _, err := repos.Deposits.Lock(ctx, id, tenantID); err != nil {
			return err
		}
		if stored, err := repos.Deposits.Receipt(ctx, movementID, tenantID); err != nil || stored != nil {
			receipt = stored
			return err
		}
		number, err := repos.Sequences.NextNumber(ctx, tenantID, depositPrefix, year)
		if err != nil {
			return err
		}
		receipt.Number = fmt.Sprintf("%s-%d-%05d", depositPrefix, year, number)
		head := documentHead{Number: receipt.Number, Date: Today(), Created: time.Now()}
		if receipt.PDF, err = renderSheet(depositSheet(head, deposit, deposit.Movements[:at+1]), *issuer, snapshot); err != nil {
			return err
		}
		return repos.Deposits.SaveReceipt(ctx, receipt)
	})
	if err != nil {
		return nil, err
	}
	return receipt, nil
}
