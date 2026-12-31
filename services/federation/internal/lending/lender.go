package lending

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/services/federation/internal/peer"
)

// Actions of the borrower.
const (
	actionRequest     = "request" // a new loan, or other terms for one that is not confirmed
	actionChange      = "change"  // other terms for a confirmed loan
	actionAgree       = "agree"
	actionRefuse      = "refuse"
	actionWithdraw    = "withdraw"
	actionBroughtBack = "brought_back"
)

// request is the message of the borrower. Prices are those it has seen.
type request struct {
	ID       uuid.UUID `json:"id"`
	Version  int       `json:"version"`
	Action   string    `json:"action"`
	Terms    *Terms    `json:"terms,omitempty"`    // request and change
	Proposal int       `json:"proposal,omitempty"` // agree and refuse: which one
	Note     string    `json:"note"`
}

// Events the lender reports.
const (
	eventReceived       = "received"
	eventConfirmed      = "confirmed"
	eventProposed       = "proposed"
	eventDeclined       = "declined"
	eventChangeDeclined = "change_declined"
	eventTooLate        = "too_late"
	eventProgress       = "progress"
	eventWithdrawn      = "withdrawn"
)

// state is the complete state of a loan as the lender reports it.
type state struct {
	ID       uuid.UUID `json:"id"`
	Version  int       `json:"version"`
	Request  int       `json:"request"` // last message of the borrower it takes into account
	Status   string    `json:"status"`
	Terms    Terms     `json:"terms"`
	Proposal *Terms    `json:"proposal"`
	Wish     *Terms    `json:"wish"`
	Devices  []Device  `json:"devices"`
	Event    string    `json:"event"`
	Note     string    `json:"note"`
}

// maxOpenRequests stops a partner from flooding the list.
const maxOpenRequests = 200

const unknownLoan = "Diese Anfrage ist uns nicht bekannt."

// onRequest handles everything the borrower wants from the lender.
func (s *Service) onRequest(ctx context.Context, tx pgx.Tx, partner peer.Partner, payload json.RawMessage) (any, error) {
	var r request
	if err := readable(payload, &r); err != nil {
		return nil, err
	}
	if r.ID == uuid.Nil || r.Version < 1 || r.Version > 1e6 || !validText(r.Note, maxText, false) {
		return nil, peer.Reject("Die Nachricht ist ungültig.")
	}
	if r.Terms != nil {
		if err := r.Terms.check(); err != nil {
			return nil, refusal(err)
		}
	}
	if r.Terms == nil && (r.Action == actionRequest || r.Action == actionChange) {
		return nil, peer.Reject("Die Nachricht ist ungültig.")
	}
	loan, err := load(ctx, tx, partner.TenantID, r.ID, true)
	if stderrors.Is(err, errLoanNotFound) {
		if r.Action != actionRequest {
			return nil, peer.Reject(unknownLoan)
		}
		return nil, s.receive(ctx, tx, partner, r)
	}
	if err != nil {
		return nil, err
	}
	if loan.Role != roleLender || loan.PartnerID != partner.ID {
		return nil, peer.Reject(unknownLoan)
	}
	if r.Terms != nil && r.Terms.staff() != loan.Terms.staff() {
		return nil, peer.Reject("Die Nachricht ist ungültig.")
	}
	if r.Version <= loan.RequestVersion {
		return nil, nil // overtaken by a newer message
	}
	loan.RequestVersion = r.Version
	event, err := s.apply(ctx, tx, loan, r)
	if err != nil {
		return nil, err
	}
	return nil, s.report(ctx, tx, loan, event, "")
}

// receive stores a new request with the own prices.
func (s *Service) receive(ctx context.Context, tx pgx.Tx, partner peer.Partner, r request) error {
	if !r.Terms.staff() {
		if err := s.requireOpen(ctx, tx, partner.TenantID); err != nil {
			return err
		}
	}
	var open int
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM federation_loans WHERE partner_id=$1 AND role='lender' AND status='requested'`, partner.ID).Scan(&open); err != nil {
		return wrap("open requests", err)
	}
	if open >= maxOpenRequests {
		return peer.Reject("Es sind schon zu viele Anfragen offen. Bitte zuerst alte zurückziehen.")
	}
	terms, err := s.price(ctx, tx, partner, *r.Terms)
	if err != nil {
		return err
	}
	loan := &Loan{TenantID: partner.TenantID, ID: r.ID, Role: roleLender, PartnerID: partner.ID, PartnerName: partner.Name, Status: StatusRequested, Terms: *terms, Wish: terms,
		Message: r.Note, Attempt: 1, RequestVersion: r.Version}
	if err := insert(ctx, tx, loan); err != nil {
		return err
	}
	if err := record(ctx, tx, loan, "", "Anfrage von "+partner.Name, r.Note, loan.either("Neue Leihanfrage von "+partner.Name, "Neue Personalanfrage von "+partner.Name)); err != nil {
		return err
	}
	return s.report(ctx, tx, loan, eventReceived, "")
}

// price replaces what the borrower wrote by the own names and prices.
func (s *Service) price(ctx context.Context, tx pgx.Tx, partner peer.Partner, wanted Terms) (*Terms, error) {
	if wanted.staff() {
		return s.staffTerms(ctx, partner.TenantID, wanted)
	}
	items, _, err := s.assess(ctx, tx, partner.TenantID, partner.ID, wanted.From, wanted.Until, wanted.Lines)
	if err != nil {
		return nil, err
	}
	terms := Terms{From: wanted.From, Until: wanted.Until, Lines: make([]Line, len(items))}
	for i, item := range items {
		if item.ID == uuid.Nil {
			return nil, peer.Reject("„" + wanted.Lines[i].Name + "“ wird nicht oder nicht mehr für Sie freigegeben. Bitte neu suchen.")
		}
		terms.Lines[i] = Line{Ref: item.Ref, Name: item.Name, Unit: item.Unit, Quantity: item.Quantity, Pieces: item.Pieces, Price: item.Price, Seen: wanted.Lines[i].Price}
	}
	if err := terms.check(); err != nil {
		return nil, refusal(err)
	}
	return &terms, nil
}

// apply changes the loan as the borrower wishes, as far as nobody has to decide.
func (s *Service) apply(ctx context.Context, tx pgx.Tx, loan *Loan, r request) (string, error) {
	now := time.Now()
	if loan.final() {
		return eventTooLate, nil
	}
	if r.Note != "" {
		loan.Message = r.Note
	}
	partner := loan.partner()
	switch r.Action {
	case actionRequest, actionChange:
		terms, err := s.changedTerms(ctx, tx, loan, *r.Terms)
		if err != nil {
			return "", err
		}
		loan.Wish, loan.Proposal = terms, nil
		text, notice := "Anfrage geändert", loan.either(partner.Name+" hat die Leihanfrage geändert", partner.Name+" hat die Personalanfrage geändert")
		if loan.Status == StatusRequested {
			loan.Terms = *terms
		} else {
			text, notice = "Änderung gewünscht: "+terms.period()+", "+terms.summary(), loan.either(partner.Name+" möchte eine Leihe ändern", partner.Name+" möchte einen Personaleinsatz ändern")
		}
		return eventReceived, record(ctx, tx, loan, "", text, r.Note, notice)
	case actionAgree:
		if loan.Proposal == nil || loan.Proposal.Version != r.Proposal {
			return eventTooLate, nil
		}
		agreed := *loan.Proposal
		agreed.Version = 0
		agreed.agreedPrices()
		loan.Wish, loan.Proposal = &agreed, nil
		if loan.Status == StatusRequested {
			loan.Terms = agreed
		}
		return eventReceived, record(ctx, tx, loan, "", partner.Name+" ist mit Ihrem Vorschlag einverstanden", r.Note, partner.Name+" nimmt Ihren Vorschlag an")
	case actionRefuse:
		if loan.Proposal == nil || loan.Proposal.Version != r.Proposal {
			return eventTooLate, nil
		}
		loan.Proposal = nil
		return eventReceived, record(ctx, tx, loan, "", partner.Name+" lehnt Ihren Vorschlag ab", r.Note, partner.Name+" lehnt Ihren Vorschlag ab")
	case actionWithdraw:
		return s.withdrawn(ctx, tx, loan, r.Note)
	case actionBroughtBack:
		if !loan.issued() {
			return eventTooLate, nil
		}
		loan.BroughtBackAt = &now
		return eventReceived, record(ctx, tx, loan, "", partner.Name+" meldet: Die Geräte sind zurückgebracht", r.Note, partner.Name+" hat Geräte zurückgebracht")
	}
	return "", peer.Reject("Diese Funktion kennt unser CrateDesk noch nicht.")
}

// changedTerms keeps agreed prices as long as the period stays the same.
func (s *Service) changedTerms(ctx context.Context, tx pgx.Tx, loan *Loan, wanted Terms) (*Terms, error) {
	terms, err := s.price(ctx, tx, loan.partner(), wanted)
	if err == nil && loan.Status != StatusRequested && terms.samePeriod(loan.Terms) && !terms.staff() {
		loan.keepPrices(terms)
	}
	return terms, err
}

// withdrawn ends the loan unless something was handed over already.
func (s *Service) withdrawn(ctx context.Context, tx pgx.Tx, loan *Loan, note string) (string, error) {
	if loan.begun() {
		return eventTooLate, nil
	}
	if loan.ProjectID != nil && !loan.Terms.staff() {
		devices, err := s.services.lent(ctx, loan.TenantID, *loan.ProjectID)
		if err != nil {
			return "", err
		}
		if slices.ContainsFunc(devices, func(d lentDevice) bool { return d.CheckedOut > 0 }) {
			return eventTooLate, nil
		}
	}
	loan.finish(StatusWithdrawn)
	text := loan.either(loan.PartnerName+" hat die Leihe zurückgezogen", loan.PartnerName+" hat die Personalanfrage zurückgezogen")
	if loan.ProjectID != nil {
		note = join(note, "Bitte die Reservierung aufheben.")
	}
	return eventWithdrawn, record(ctx, tx, loan, "", text, note, text)
}

func join(a, b string) string {
	if a == "" {
		return b
	}
	return a + "\n" + b
}

// finish ends a loan that did not come about.
func (l *Loan) finish(status string) {
	now := time.Now()
	l.Status, l.Wish, l.Proposal, l.Devices, l.Notes, l.ClosedAt, l.DueAt = status, nil, nil, []Device{}, []string{}, &now, nil
}

// report saves the loan of the lender and tells the borrower its new state. If
// the connection is gone, the state follows once there is a new one.
func (s *Service) report(ctx context.Context, tx pgx.Tx, loan *Loan, event, note string) error {
	loan.StateVersion++
	if loan.Proposal != nil && loan.Proposal.Version == 0 {
		loan.Proposal.Version = loan.StateVersion
	}
	message := state{ID: loan.ID, Version: loan.StateVersion, Request: loan.RequestVersion, Status: loan.Status, Terms: loan.Terms, Proposal: loan.Proposal,
		Wish: loan.Wish, Devices: loan.Devices, Event: event, Note: note}
	message.Terms.Lines = slices.Clone(loan.Terms.Lines)
	for i := range message.Terms.Lines {
		message.Terms.Lines[i].Seen = nil
	}
	if err := s.send(ctx, tx, loan, kindState, message); err != nil {
		return err
	}
	return save(ctx, tx, loan)
}

// send hands a message to the partner connection and keeps a copy for the case
// that the connection has to be made anew.
func (s *Service) send(ctx context.Context, tx pgx.Tx, loan *Loan, kind string, message any) error {
	raw, err := json.Marshal(message)
	if err != nil {
		return wrap("encode", err)
	}
	loan.outgoing = raw
	id, err := s.link.Send(ctx, tx, loan.partner(), kind, json.RawMessage(raw))
	if stderrors.Is(err, peer.ErrNotConnected) || stderrors.Is(err, peer.ErrPartnerPaused) {
		id, err = uuid.Nil, nil // the worker tries again as soon as there is a connection
	}
	loan.MessageID = &id
	return err
}
