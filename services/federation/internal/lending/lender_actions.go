package lending

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
)

// Caller is the signed-in person. Authorization is passed on, so the other
// services check rights and company themselves.
type Caller struct {
	TenantID, UserID uuid.UUID
	Name             string
	Authorization    string
}

// Input of an action. Revision is the one the person has seen.
type Input struct {
	Revision   int        `json:"revision"`
	Note       string     `json:"note"`
	Terms      *Terms     `json:"terms"`
	CustomerID *uuid.UUID `json:"customer_id"`
	Crew       *[]Placed  `json:"crew"` // who goes to a partner; nil: unchanged
}

// ConfirmBudget is enough for quote, project and all reservations.
const ConfirmBudget = 90 * time.Second

// change runs an action on a locked loan of the given role.
func (s *Service) change(ctx context.Context, caller Caller, id uuid.UUID, in Input, role string, work func(pgx.Tx, *Loan) error) (*Loan, error) {
	if !validText(in.Note, maxText, false) {
		return nil, bad("Der Text darf höchstens %d Zeichen haben.", maxText)
	}
	var loan *Loan
	err := database.WithTx(ctx, s.pool, func(tx pgx.Tx) (err error) {
		if loan, err = load(ctx, tx, caller.TenantID, id, true); err != nil {
			return err
		}
		if loan.Role != role {
			return errLoanNotFound
		}
		if loan.Revision != in.Revision {
			return errChanged
		}
		return work(tx, loan)
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, caller.TenantID, id)
}

// Confirm accepts what the borrower wants: a new loan becomes a quote and a
// project with reservations, a change moves the project. Repeating it continues
// where it stopped and never books twice.
func (s *Service) Confirm(ctx context.Context, caller Caller, id uuid.UUID, in Input) (*Loan, error) {
	// A closed browser tab must not leave the work half done.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ConfirmBudget)
	defer cancel()
	var refused error // reported after what was reached so far has been saved
	loan, err := s.change(ctx, caller, id, in, roleLender, func(tx pgx.Tx, loan *Loan) error {
		if loan.Wish == nil || loan.final() {
			return errNotNow
		}
		if loan.Proposal != nil {
			return conflict("Bitte erst die Antwort des Partners auf Ihren Vorschlag abwarten.")
		}
		for _, line := range loan.Wish.Lines {
			if line.Price == nil || !samePrice(line.Price, line.Seen) {
				return conflict("Der Partner kennt den Preis für „%s“ noch nicht. Bitte über „Änderung vorschlagen“ den Preis nennen.", line.Name)
			}
		}
		// Two requests must not be given the same device.
		var alone bool
		if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('lending:'||$1,0))`, caller.TenantID.String()).Scan(&alone); err != nil {
			return wrap("lock", err)
		}
		if !alone {
			return errors.New("CONFIRM_BUSY", "Gerade wird eine andere Anfrage zugesagt. Bitte gleich noch einmal versuchen.", 409)
		}
		var err error
		if loan.Status == StatusRequested {
			refused, err = s.book(ctx, tx, caller, loan, in)
		} else {
			refused, err = s.rebook(ctx, caller, loan, in)
		}
		if err != nil {
			return err
		}
		if refused != nil {
			return save(ctx, tx, loan)
		}
		text := "Zugesagt: " + loan.Wish.summary() + ", " + loan.Wish.period()
		now := time.Now()
		loan.Terms, loan.Wish, loan.Answer, loan.DueAt = *loan.Wish, nil, in.Note, &now
		if loan.Status == StatusRequested {
			loan.Status = StatusConfirmed
		}
		if err := record(ctx, tx, loan, caller.Name, text, in.Note, ""); err != nil {
			return err
		}
		return s.report(ctx, tx, loan, eventConfirmed, in.Note)
	})
	if err == nil {
		err = refused
	}
	return loan, err
}

// book creates quote and project once and checks that everything is reserved.
// refused explains what is missing; the project stays, so it can be completed.
func (s *Service) book(ctx context.Context, tx pgx.Tx, caller Caller, loan *Loan, in Input) (refused, err error) {
	var plan *staffing
	if loan.Wish.staff() {
		if plan, err = s.choose(ctx, caller, loan, *loan.Wish, in.Crew); err != nil {
			return nil, err
		}
	}
	if loan.ProjectID == nil {
		customer, err := s.linkedCustomer(ctx, tx, caller, loan.PartnerID, in.CustomerID)
		if err != nil {
			return nil, err
		}
		material := &offer{}
		if plan == nil {
			var items []Item
			if items, material, err = s.assess(ctx, tx, loan.TenantID, loan.PartnerID, loan.Wish.From, loan.Wish.Until, loan.Wish.Lines); err != nil {
				return nil, err
			}
			// With a quote an earlier attempt was interrupted; its project may hold the devices.
			if err := complete(loan.Wish.Lines, items, material); err != nil && loan.QuoteID == nil {
				return nil, err
			}
		}
		quote, err := s.quote(ctx, caller, loan, customer, uuid.NewSHA1(loan.ID, []byte(fmt.Sprint("quote", loan.Attempt))))
		if err != nil {
			return nil, err
		}
		loan.QuoteID = &quote.ID
		project, name, err := s.project(ctx, caller, loan, customer, quote, material)
		if err != nil {
			return err, nil
		}
		loan.ProjectID, loan.ProjectName = &project, name
		if err := s.services.Invoice.Patch(ctx, "/api/v1/quotes/"+quote.ID.String()+"/project", caller.Authorization, map[string]any{"project_id": project}, nil); err != nil {
			return err, nil
		}
	}
	if plan != nil {
		return s.place(ctx, caller, loan, plan), nil
	}
	missing, err := s.takeStock(ctx, loan, *loan.Wish)
	if err != nil || len(missing) == 0 {
		return nil, err
	}
	return conflict("Noch nicht alles ist reserviert. Es fehlt: %s. Bitte im Projekt ergänzen oder tauschen und dann erneut zusagen, oder die Reservierung aufheben.", notify.List(missing, 5)), nil
}

// takeStock reads the devices in the project into the loan.
func (s *Service) takeStock(ctx context.Context, loan *Loan, terms Terms) (missing []string, err error) {
	devices, err := s.services.lent(ctx, loan.TenantID, *loan.ProjectID)
	if err != nil {
		return nil, err
	}
	reported, missing, extra := match(loan.ID, terms, devices)
	if len(reported) > maxDevices {
		return nil, conflict("Eine Leihe kann höchstens %d einzelne Geräte umfassen. Bitte auf mehrere aufteilen.", maxDevices)
	}
	loan.Devices, loan.Notes = reported, stockNotes(missing, extra)
	return missing, nil
}

// complete names everything that is not free.
func complete(lines []Line, items []Item, offer *offer) error {
	missing := []string{}
	for i, line := range lines {
		switch {
		case items[i].ID == uuid.Nil:
			return conflict("„%s“ ist nicht mehr für diesen Partner freigegeben. Bitte wieder freigeben oder eine Änderung vorschlagen.", line.Name)
		case items[i].Available < line.Quantity && len(offer.Lines[i].Missing) > 0:
			for _, part := range offer.Lines[i].Missing {
				missing = append(missing, fmt.Sprintf("%d × %s", part.Quantity, part.Name))
			}
		case items[i].Available < line.Quantity:
			missing = append(missing, fmt.Sprintf("%d × %s", line.Quantity-items[i].Available, line.Name))
		}
	}
	if len(missing) > 0 {
		return conflict("In diesem Zeitraum nicht frei: %s. Sie können eine Änderung vorschlagen oder ablehnen.", notify.List(missing, 5))
	}
	return nil
}

// rebook moves the project of a confirmed loan. Devices are added or removed by
// people in the project; here it is only checked. Own staff moves along; refused
// says why that failed after everything else was done.
func (s *Service) rebook(ctx context.Context, caller Caller, loan *Loan, in Input) (refused, err error) {
	if loan.ProjectID == nil {
		return nil, errNotNow
	}
	if !loan.Wish.staff() {
		return nil, s.rebookProject(ctx, caller, loan)
	}
	plan, err := s.choose(ctx, caller, loan, *loan.Wish, in.Crew)
	if err == nil {
		err = s.rebookProject(ctx, caller, loan)
	}
	if err != nil {
		return nil, err
	}
	return s.place(ctx, caller, loan, plan), nil
}

func (s *Service) rebookProject(ctx context.Context, caller Caller, loan *Loan) error {
	var missing []string
	if !loan.Wish.staff() {
		var err error
		if missing, err = s.takeStock(ctx, loan, *loan.Wish); err != nil {
			return err
		}
	}
	if len(missing) > 0 {
		return conflict("Bitte zuerst im Projekt „%s“ ergänzen: %s. Danach hier bestätigen.", loan.ProjectName, notify.List(missing, 5))
	}
	if !loan.Wish.samePeriod(loan.Terms) || loan.Wish.Place != loan.Terms.Place {
		body := map[string]any{"start_at": loan.Wish.From.Format(time.RFC3339), "end_at": loan.Wish.Until.Format(time.RFC3339)}
		if loan.Wish.staff() {
			body["venue_address"] = loan.Wish.Place
		}
		if err := s.services.Project.Put(ctx, "/api/v1/projects/"+loan.ProjectID.String(), caller.Authorization, body, nil); err != nil {
			return err
		}
	}
	if loan.Wish.same(loan.Terms) || loan.QuoteID == nil {
		return nil
	}
	// The customer sees one valid quote: the new one replaces the old one.
	terms, err := partnerTerms(ctx, s.pool, loan.TenantID, loan.PartnerID)
	if err != nil || terms.CustomerID == nil {
		return err
	}
	customer, err := s.customer(ctx, caller, *terms.CustomerID)
	if err != nil {
		return err
	}
	quote, err := s.quote(ctx, caller, loan, customer, uuid.NewSHA1(loan.ID, []byte(fmt.Sprint("change", loan.RequestVersion))))
	if err != nil {
		return err
	}
	if err := s.services.Invoice.Patch(ctx, "/api/v1/quotes/"+quote.ID.String()+"/project", caller.Authorization, map[string]any{"project_id": loan.ProjectID}, nil); err != nil {
		return err
	}
	if quote.ID == *loan.QuoteID {
		return nil // an earlier attempt got this far
	}
	cancelled, err := s.cancelQuote(ctx, caller, *loan.QuoteID)
	if err != nil {
		return err
	}
	if !cancelled {
		loan.Notes = append(loan.Notes, "Das erste Angebot ist schon abgerechnet. Bitte prüfen, ob die Rechnung zur Änderung passt.")
	}
	loan.QuoteID = &quote.ID
	return nil
}

// Propose sends other terms to the borrower, who has to agree first.
func (s *Service) Propose(ctx context.Context, caller Caller, id uuid.UUID, in Input) (*Loan, error) {
	return s.change(ctx, caller, id, in, roleLender, func(tx pgx.Tx, loan *Loan) error {
		if loan.Wish == nil || loan.final() || in.Terms == nil {
			return errNotNow
		}
		if loan.Status == StatusRequested && (loan.ProjectID != nil || loan.QuoteID != nil) {
			return conflict("Bitte zuerst die Reservierung aufheben.")
		}
		proposal := *in.Terms
		proposal.Version, proposal.Place = 0, loan.Wish.Place
		if err := proposal.complete(loan); err != nil {
			return err
		}
		for _, line := range proposal.Lines {
			if wanted := loan.Wish.line(line.Ref); wanted == nil || line.Quantity > wanted.Quantity {
				return bad("Der Vorschlag darf nicht mehr enthalten als angefragt.")
			}
			if line.Price == nil {
				return bad("Bitte für „%s“ einen Preis angeben. 0 Euro ist möglich.", line.Name)
			}
		}
		loan.Proposal, loan.Answer = &proposal, in.Note
		text := "Vorschlag an den Partner: " + proposal.summary() + ", " + proposal.period()
		if err := record(ctx, tx, loan, caller.Name, text, in.Note, ""); err != nil {
			return err
		}
		return s.report(ctx, tx, loan, eventProposed, in.Note)
	})
}

// Decline refuses a request or only the change of a confirmed loan. all also
// cancels a confirmed loan as long as nothing was handed over.
func (s *Service) Decline(ctx context.Context, caller Caller, id uuid.UUID, in Input, all bool) (*Loan, error) {
	return s.change(ctx, caller, id, in, roleLender, func(tx pgx.Tx, loan *Loan) error {
		if loan.final() || !all && loan.Wish == nil || all && loan.begun() {
			return errNotNow
		}
		loan.Answer = in.Note
		if loan.Status != StatusRequested && !all {
			loan.Wish, loan.Proposal = nil, nil
			if err := record(ctx, tx, loan, caller.Name, "Änderungswunsch abgelehnt", in.Note, ""); err != nil {
				return err
			}
			return s.report(ctx, tx, loan, eventChangeDeclined, in.Note)
		}
		text := "Abgelehnt"
		if loan.Status != StatusRequested {
			text = "Zusage zurückgenommen"
		}
		if err := s.release(ctx, caller, loan); err != nil {
			return err
		}
		loan.finish(StatusDeclined)
		if err := record(ctx, tx, loan, caller.Name, text, in.Note, ""); err != nil {
			return err
		}
		return s.report(ctx, tx, loan, eventDeclined, in.Note)
	})
}

// Release cancels the reservations of a loan that was withdrawn or could not be
// booked completely. The next attempt starts with free devices again.
func (s *Service) Release(ctx context.Context, caller Caller, id uuid.UUID, in Input) (*Loan, error) {
	return s.change(ctx, caller, id, in, roleLender, func(tx pgx.Tx, loan *Loan) error {
		if loan.ProjectID == nil && loan.QuoteID == nil || loan.Status != StatusRequested && loan.Status != StatusWithdrawn {
			return errNotNow
		}
		if err := s.release(ctx, caller, loan); err != nil {
			return err
		}
		if err := record(ctx, tx, loan, caller.Name, "Reservierung aufgehoben", in.Note, ""); err != nil {
			return err
		}
		return save(ctx, tx, loan)
	})
}

// release may be repeated after an interruption.
func (s *Service) release(ctx context.Context, caller Caller, loan *Loan) error {
	if err := s.unplace(ctx, caller, loan, loan.Crew); err != nil {
		return err
	}
	if loan.ProjectID != nil {
		if err := s.cancelProject(ctx, caller, *loan.ProjectID); err != nil {
			return err
		}
	}
	if loan.QuoteID != nil {
		if _, err := s.cancelQuote(ctx, caller, *loan.QuoteID); err != nil {
			return err
		}
	}
	loan.ProjectID, loan.QuoteID, loan.ProjectName, loan.Devices, loan.Notes = nil, nil, "", []Device{}, []string{}
	loan.Attempt++
	return nil
}

func (s *Service) cancelProject(ctx context.Context, caller Caller, id uuid.UUID) error {
	project := id.String()
	var reservations []struct {
		ID     uuid.UUID `json:"id"`
		Status string    `json:"status"`
	}
	if _, err := s.services.Project.Get(ctx, "/api/v1/reservations?project_id="+project, caller.Authorization, &reservations); err != nil {
		return err
	}
	for _, reservation := range reservations {
		if reservation.Status == "cancelled" {
			continue
		}
		body := map[string]any{"operation_id": uuid.NewSHA1(reservation.ID, []byte("loan-release")), "status": "cancelled"}
		if err := s.services.Project.Patch(ctx, "/api/v1/reservations/"+reservation.ID.String()+"/status", caller.Authorization, body, nil); err != nil {
			return err
		}
	}
	body := map[string]any{"operation_id": uuid.NewSHA1(id, []byte("loan-release")), "status": "cancelled"}
	return s.services.Project.Patch(ctx, "/api/v1/projects/"+project+"/status", caller.Authorization, body, nil)
}

// cancelQuote reports false if the quote was already turned into an invoice.
func (s *Service) cancelQuote(ctx context.Context, caller Caller, id uuid.UUID) (bool, error) {
	err := s.services.Invoice.Patch(ctx, "/api/v1/quotes/"+id.String()+"/status", caller.Authorization, map[string]string{"status": "cancelled"}, nil)
	if isStatus(err, 409) {
		var quote quoteRecord
		if _, err := s.services.Invoice.Get(ctx, "/api/v1/quotes/"+id.String(), caller.Authorization, &quote); err != nil {
			return false, err
		}
		return quote.Status == "cancelled", nil
	}
	return err == nil, err
}

type customerRecord struct {
	ID       uuid.UUID `json:"id"`
	TenantID uuid.UUID `json:"tenant_id"`
	Name     string    `json:"company_name"`
	Email    string    `json:"email"`
	Phone    string    `json:"phone"`
	Street   string    `json:"billing_address_street"`
	Zip      string    `json:"billing_address_zip"`
	City     string    `json:"billing_address_city"`
}

func (s *Service) customer(ctx context.Context, caller Caller, id uuid.UUID) (*customerRecord, error) {
	record := &customerRecord{}
	_, err := s.services.Customer.Get(ctx, "/api/v1/customers/"+id.String(), caller.Authorization, record)
	if isStatus(err, 404) || err == nil && (record.ID != id || record.TenantID != caller.TenantID) {
		return nil, bad("Der gewählte Kunde wurde nicht gefunden.")
	}
	return record, err
}

// linkedCustomer returns the customer of the partner and remembers a new choice.
func (s *Service) linkedCustomer(ctx context.Context, tx pgx.Tx, caller Caller, partner uuid.UUID, chosen *uuid.UUID) (*customerRecord, error) {
	terms, err := partnerTerms(ctx, tx, caller.TenantID, partner)
	if err != nil {
		return nil, err
	}
	if chosen == nil {
		chosen = terms.CustomerID
	}
	if chosen == nil {
		return nil, errors.New("CUSTOMER_REQUIRED", "Bitte einmal auswählen, welcher Kunde diese Partnerfirma ist. Darauf laufen Angebot und Rechnung.", 409)
	}
	customer, err := s.customer(ctx, caller, *chosen)
	if err != nil {
		return nil, err
	}
	if terms.CustomerID == nil || *terms.CustomerID != *chosen {
		if _, err := tx.Exec(ctx, `INSERT INTO federation_lending_terms(tenant_id,partner_id,customer_id) VALUES($1,$2,$3)
			ON CONFLICT(partner_id) DO UPDATE SET customer_id=$3,updated_at=NOW()`, caller.TenantID, partner, chosen); err != nil {
			return nil, wrap("link customer", err)
		}
	}
	return customer, nil
}

type quoteRecord struct {
	ID     uuid.UUID `json:"id"`
	Number string    `json:"quote_number"`
	Status string    `json:"status"`
}

// quote creates the accepted quote for the open wish; the same key never makes a second one.
func (s *Service) quote(ctx context.Context, caller Caller, loan *Loan, customer *customerRecord, key uuid.UUID) (*quoteRecord, error) {
	var small struct {
		Value struct {
			Enabled bool `json:"enabled"`
		} `json:"value"`
	}
	if _, err := s.services.Auth.Get(ctx, "/api/v1/config/finance.kleinunternehmer", caller.Authorization, &small); err != nil && !isStatus(err, 404) {
		return nil, err
	}
	items := make([]map[string]any, len(loan.Wish.Lines))
	for i, line := range loan.Wish.Lines {
		items[i] = map[string]any{"description": line.Name, "quantity": line.Quantity, "unit": line.Unit, "unit_price": *line.Price}
		if line.Kind != kindStaff {
			items[i]["article"] = line.Ref
		}
	}
	address := strings.TrimSpace(customer.Street + "\n" + strings.TrimSpace(customer.Zip+" "+customer.City))
	quote := &quoteRecord{}
	if err := s.services.Invoice.Post(ctx, "/api/v1/quotes", caller.Authorization, map[string]any{
		"customer_id": customer.ID, "customer_name": customer.Name, "customer_email": customer.Email, "customer_address": address,
		"subject": loan.either("Verleih "+loan.Wish.period(), "Personal "+loan.Wish.period()), "notes": "Über die Partnerverbindung angefragt und zugesagt.",
		"kleinunternehmer": small.Value.Enabled, "shop_order_id": key, "items": items}, quote); err != nil {
		return nil, err
	}
	steps := []string{"draft", "sent", "accepted"}
	at := slices.Index(steps, quote.Status)
	if at < 0 {
		return nil, conflict("Das Angebot %s wurde inzwischen storniert oder abgelehnt. Bitte die Reservierung aufheben und erneut zusagen.", quote.Number)
	}
	for _, status := range steps[at+1:] {
		if err := s.services.Invoice.Patch(ctx, "/api/v1/quotes/"+quote.ID.String()+"/status", caller.Authorization, map[string]string{"status": status}, nil); err != nil {
			return nil, err
		}
	}
	return quote, nil
}

// project turns the quote into a project with the proposed free devices.
func (s *Service) project(ctx context.Context, caller Caller, loan *Loan, customer *customerRecord, quote *quoteRecord, offer *offer) (uuid.UUID, string, error) {
	positions := []map[string]any{}
	for _, line := range offer.Lines {
		for _, item := range line.Allocations {
			positions = append(positions, map[string]any{"description": item.Name, "equipment_id": item.EquipmentID, "quantity": item.Quantity})
		}
	}
	if len(positions) > maxDevices {
		return uuid.Nil, "", conflict("Eine Leihe kann höchstens %d einzelne Geräte umfassen. Bitte auf mehrere aufteilen.", maxDevices)
	}
	var answer struct {
		Project struct {
			ID   uuid.UUID `json:"id"`
			Name string    `json:"name"`
		} `json:"project"`
	}
	err := s.services.Project.Post(ctx, "/api/v1/projects/from-quote", caller.Authorization, map[string]any{
		"quote_id": quote.ID, "quote_number": quote.Number, "customer_id": customer.ID, "name": clip(loan.either("Verleih an "+loan.PartnerName, "Personal für "+loan.PartnerName), 200), "venue_address": loan.Wish.Place,
		"start_at": loan.Wish.From.Format(time.RFC3339), "end_at": loan.Wish.Until.Format(time.RFC3339),
		"contact_name": customer.Name, "contact_email": customer.Email, "contact_phone": customer.Phone,
		"budget": *loan.Wish.total(), "positions": positions}, &answer)
	return answer.Project.ID, answer.Project.Name, err
}
