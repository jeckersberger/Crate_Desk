package lending

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/peer"
)

// NewLoan is a request to one partner for a project of the own company.
type NewLoan struct {
	// ID is chosen by the browser, so sending the form twice makes one loan.
	ID        uuid.UUID `json:"id"`
	PartnerID uuid.UUID `json:"partner_id"`
	ProjectID uuid.UUID `json:"project_id"`
	Terms     Terms     `json:"terms"`
	Note      string    `json:"note"`
}

// Create stores the request and sends it to the partner.
func (s *Service) Create(ctx context.Context, caller Caller, in NewLoan) (*Loan, error) {
	if in.ID == uuid.Nil || in.ProjectID == uuid.Nil {
		return nil, bad("Bitte ein Projekt auswählen, für das Sie anfragen.")
	}
	if !validText(in.Note, maxText, false) {
		return nil, bad("Der Text darf höchstens %d Zeichen haben.", maxText)
	}
	in.Terms.Version = 0
	for i := range in.Terms.Lines {
		in.Terms.Lines[i].Seen = nil
	}
	if err := in.Terms.check(); err != nil {
		return nil, err
	}
	if !in.Terms.Until.After(time.Now()) {
		return nil, bad("Der Zeitraum liegt in der Vergangenheit.")
	}
	project, err := s.projects.ProjectName(ctx, caller.Authorization, caller.TenantID, in.ProjectID)
	if err != nil {
		return nil, err
	}
	err = database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		if existing, err := load(ctx, tx, caller.TenantID, in.ID, false); err == nil && existing.PartnerID == in.PartnerID && existing.Role == roleBorrower {
			return nil
		} else if err == nil {
			return errChanged
		} else if !stderrors.Is(err, errLoanNotFound) {
			return err
		}
		loan := &Loan{TenantID: caller.TenantID, ID: in.ID, Role: roleBorrower, PartnerID: in.PartnerID, Status: StatusRequested, Terms: in.Terms, Wish: &in.Terms,
			Message: in.Note, ProjectID: &in.ProjectID, ProjectName: clip(project, 255), Attempt: 1, CreatedBy: &caller.UserID}
		// The partner has to be connected now; later messages may wait.
		if err := s.connected(ctx, caller.TenantID, in.PartnerID); err != nil {
			return err
		}
		if err := insert(ctx, tx, loan); err != nil {
			return err
		}
		if err := record(ctx, tx, loan, caller.Name, "Angefragt: "+loan.Terms.summary()+", "+loan.Terms.period(), in.Note, ""); err != nil {
			return err
		}
		return s.ask(ctx, tx, loan, request{Action: actionRequest, Terms: &loan.Terms, Note: in.Note})
	})
	if err != nil {
		return nil, err
	}
	return s.Get(ctx, caller.TenantID, in.ID)
}

const maxAskedTerms = 20

// asked finds own terms again. Without prices it is enough that period and
// quantities are the same.
func (l *Loan) asked(reported *Terms, prices bool) *Terms {
	for i := len(l.Asked) - 1; reported != nil && i >= 0; i-- {
		if own := &l.Asked[i]; own.same(*reported) || !prices && own.sameQuantities(*reported) {
			return own
		}
	}
	return nil
}

func (s *Service) connected(ctx context.Context, tenant, partner uuid.UUID) error {
	if err := s.ownPartner(ctx, tenant, partner); err != nil {
		return err
	}
	var ready bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM federation_partners p JOIN federation_connections c ON c.partner_id=p.id
		WHERE p.tenant_id=$1 AND p.id=$2 AND p.status='active' AND c.disconnected_at IS NULL)`, tenant, partner).Scan(&ready); err != nil {
		return wrap("connection", err)
	}
	if !ready {
		return peer.ErrNotConnected
	}
	return nil
}

// ask sends a message to the lender and remembers that its answer is still open.
func (s *Service) ask(ctx context.Context, tx pgx.Tx, loan *Loan, r request) error {
	if loan.Wish != nil {
		loan.Asked = append(loan.Asked[max(0, len(loan.Asked)-maxAskedTerms+1):], *loan.Wish)
	}
	loan.RequestVersion++
	r.ID, r.Version, loan.Pending = loan.ID, loan.RequestVersion, r.Action
	if err := s.send(ctx, tx, loan, kindRequest, r); err != nil {
		return err
	}
	return save(ctx, tx, loan)
}

// Act lets the borrower answer, change, withdraw or announce the return.
func (s *Service) Act(ctx context.Context, caller Caller, id uuid.UUID, action string, in Input) (*Loan, error) {
	return s.change(ctx, caller, id, in, roleBorrower, func(tx pgx.Tx, loan *Loan) error {
		if loan.final() || loan.Pending == actionWithdraw {
			return errNotNow
		}
		message, text := request{Action: action, Note: in.Note}, ""
		switch action {
		case actionAgree, actionRefuse:
			if loan.Proposal == nil {
				return errNotNow
			}
			message.Proposal, text = loan.Proposal.Version, "Vorschlag abgelehnt"
			if action == actionAgree {
				text = "Vorschlag angenommen: " + loan.Proposal.summary() + ", " + loan.Proposal.period()
				agreed := *loan.Proposal
				agreed.Version, loan.Wish = 0, &agreed
				if loan.Status == StatusRequested {
					loan.Terms = agreed
				}
			}
			loan.Proposal = nil
		case actionChange:
			if in.Terms == nil {
				return errNotNow
			}
			wanted := *in.Terms
			wanted.Version = 0
			if err := wanted.complete(loan); err != nil {
				return err
			}
			if loan.Status != StatusRequested && wanted.same(loan.Terms) {
				return bad("Es wurde nichts geändert.")
			}
			loan.Wish, loan.Proposal, message.Terms = &wanted, nil, &wanted
			text = "Änderung angefragt: " + wanted.summary() + ", " + wanted.period()
			if loan.Status == StatusRequested {
				loan.Terms, message.Action = wanted, actionRequest
			}
		case actionWithdraw:
			if loan.Terms.staff() && loan.begun() {
				return conflict("Der Einsatz hat schon begonnen. Bitte direkt mit dem Partner sprechen.")
			}
			if loan.issued() {
				return conflict("Es wurden schon Geräte ausgegeben. Die Leihe endet mit der Rückgabe.")
			}
			text = "Zurückgezogen"
		case actionBroughtBack:
			if !loan.issued() {
				return errNotNow
			}
			now := time.Now()
			loan.BroughtBackAt, text = &now, "Geräte zurückgebracht"
		default:
			return errNotNow
		}
		if err := record(ctx, tx, loan, caller.Name, text, in.Note, ""); err != nil {
			return err
		}
		return s.ask(ctx, tx, loan, message)
	})
}

// End closes a loan here when the connection is gone for good. The partner can
// no longer tell what happened to its devices.
func (s *Service) End(ctx context.Context, caller Caller, id uuid.UUID, in Input) (*Loan, error) {
	return s.change(ctx, caller, id, in, roleBorrower, func(tx pgx.Tx, loan *Loan) error {
		if loan.final() || loan.Connected {
			return errNotNow
		}
		devices, status, now := loan.Devices, StatusClosed, time.Now()
		if !loan.begun() {
			status = StatusWithdrawn
		}
		loan.finish(status)
		loan.Devices, loan.DueAt, loan.MessageID, loan.Pending = allBack(devices), &now, nil, ""
		if err := record(ctx, tx, loan, caller.Name, loan.either("Leihe ohne Verbindung zum Partner beendet", "Personalanfrage ohne Verbindung zum Partner beendet"), in.Note, ""); err != nil {
			return err
		}
		return save(ctx, tx, loan)
	})
}

func allBack(devices []Device) []Device {
	result := slices.Clone(devices)
	for i := range result {
		result[i].Out, result[i].Back = result[i].Quantity, result[i].Quantity
	}
	return result
}

// onState takes over what the lender reports about a loan that was requested here.
func (s *Service) onState(ctx context.Context, tx pgx.Tx, partner peer.Partner, payload json.RawMessage) (any, error) {
	var r state
	if err := readable(payload, &r); err != nil {
		return nil, err
	}
	loan, err := load(ctx, tx, partner.TenantID, r.ID, true)
	if stderrors.Is(err, errLoanNotFound) || err == nil && (loan.Role != roleBorrower || loan.PartnerID != partner.ID) {
		return nil, peer.Reject(unknownLoan)
	}
	if err != nil {
		return nil, err
	}
	if r.Version <= loan.StateVersion {
		return nil, nil
	}
	if err := r.check(loan); err != nil {
		return nil, err
	}
	before := *loan
	loan.StateVersion, loan.Status, loan.Devices, loan.Proposal = r.Version, r.Status, r.Devices, r.Proposal
	if terms := loan.asked(&r.Terms, true); terms != nil && r.Status != StatusRequested {
		loan.Terms = *terms
	}
	if r.Request >= loan.RequestVersion {
		loan.Pending, loan.Wish = "", loan.asked(r.Wish, false)
		if loan.Wish != nil && loan.Status == StatusRequested {
			loan.Terms = *loan.Wish
		}
	}
	if r.Note != "" {
		loan.Answer = r.Note
	}
	now := time.Now()
	if loan.final() && loan.ClosedAt == nil {
		loan.ClosedAt = &now
	} else if !loan.final() {
		loan.ClosedAt = nil
	}
	if r.Status != StatusRequested && !loan.Terms.staff() {
		loan.DueAt = &now // the own stock follows
	}
	if text, notice := describe(&before, loan, r, partner.Name); text != "" {
		if err := record(ctx, tx, loan, "", text, r.Note, notice); err != nil {
			return nil, err
		}
	}
	return nil, save(ctx, tx, loan)
}

// check refuses everything that goes beyond the own request.
func (r *state) check(loan *Loan) error {
	if r.Version > 1e6 || r.Request < 0 || !validText(r.Note, maxText, false) || !slices.Contains([]string{StatusRequested, StatusConfirmed, StatusOut, StatusReturning, StatusClosed, StatusDeclined, StatusWithdrawn}, r.Status) {
		return peer.Reject("Die Nachricht ist ungültig.")
	}
	if err := r.Terms.check(); err != nil {
		return refusal(err)
	}
	running := r.Status != StatusRequested && r.Status != StatusDeclined && r.Status != StatusWithdrawn
	terms := loan.asked(&r.Terms, true)
	if running && terms == nil {
		return peer.Reject("Der gemeldete Stand weicht von der Anfrage ab.")
	}
	if (!running || loan.Terms.staff()) && len(r.Devices) > 0 || len(r.Devices) > maxDevices {
		return peer.Reject("Es wurden mehr Geräte gemeldet als angefragt.")
	}
	pieces, seen := 0, map[uuid.UUID]bool{}
	for i, d := range r.Devices {
		if d.ID == uuid.Nil || seen[d.ID] || d.Quantity < 1 || d.Quantity > maxPiece || d.Out < 0 || d.Out > d.Quantity || d.Back < 0 || d.Back > d.Out || d.Damaged < 0 || d.Damaged > d.Back ||
			!validText(d.Name, 255, true) || !validText(d.Unit, 20, true) || !validText(d.Barcode, 255, false) || !validText(d.RFID, 255, false) || !validText(d.Serial, 255, false) {
			return peer.Reject("Ein gemeldetes Gerät ist ungültig.")
		}
		seen[d.ID] = true
		pieces += r.Devices[i].Quantity
	}
	if running && pieces > terms.pieces() {
		return peer.Reject("Es wurden mehr Geräte gemeldet als angefragt.")
	}
	if r.Proposal == nil {
		return nil
	}
	if err := r.Proposal.check(); err != nil {
		return refusal(err)
	}
	wish := loan.asked(r.Wish, false)
	if wish == nil {
		return peer.Reject("Der Vorschlag passt zu keiner Anfrage.")
	}
	r.Proposal.Place = wish.Place
	for i, line := range r.Proposal.Lines {
		wanted := wish.line(line.Ref)
		if wanted == nil || line.Quantity > wanted.Quantity || line.Price == nil {
			return peer.Reject("Der Vorschlag weicht zu weit von der Anfrage ab.")
		}
		r.Proposal.Lines[i].Name, r.Proposal.Lines[i].Unit, r.Proposal.Lines[i].Pieces, r.Proposal.Lines[i].Seen = wanted.Name, wanted.Unit, wanted.Pieces, nil
	}
	return nil
}

// describe says what is new, for the history and as a notice.
func describe(before, after *Loan, r state, partner string) (text, notice string) {
	switch r.Event {
	case eventConfirmed:
		if before.Status == StatusRequested {
			return "Zugesagt: " + after.Terms.summary() + ", " + after.Terms.period(), after.either(partner+" hat die Leihe zugesagt", partner+" hat Personal zugesagt")
		}
		return "Änderung bestätigt: " + after.Terms.summary() + ", " + after.Terms.period(), partner + " hat die Änderung bestätigt"
	case eventProposed:
		if after.Proposal != nil {
			return "Vorschlag des Partners: " + after.Proposal.summary() + ", " + after.Proposal.period(), partner + " schlägt eine Änderung vor"
		}
	case eventDeclined:
		if before.Status == StatusRequested {
			return "Abgelehnt", after.either(partner+" hat die Leihe abgelehnt", partner+" hat die Personalanfrage abgelehnt")
		}
		return "Der Partner hat seine Zusage zurückgenommen", partner + " hat die Zusage zurückgenommen"
	case eventChangeDeclined:
		return "Änderung abgelehnt", partner + " hat die Änderung abgelehnt"
	case eventWithdrawn:
		return "Der Partner hat den Rückzug bestätigt", ""
	case eventTooLate:
		if before.Pending == actionWithdraw {
			return after.either("Rückzug nicht mehr möglich, es wurden schon Geräte ausgegeben", "Rückzug nicht mehr möglich, der Einsatz hat schon begonnen"), partner + " konnte den Rückzug nicht annehmen"
		}
		return "Ihre letzte Nachricht kam zu spät. Es gilt der Stand des Partners.", after.either("Leihe von "+partner+": bitte Stand prüfen", "Personal von "+partner+": bitte Stand prüfen")
	}
	text = moved(before.Devices, after.Devices)
	if damage(after.Devices) > damage(before.Devices) {
		notice = partner + " hat beschädigte Geräte zurückgenommen"
	}
	if after.Status == StatusClosed && before.Status != StatusClosed {
		text = join(text, after.either("Leihe abgeschlossen", "Einsatz beendet"))
	}
	return text, notice
}

func damage(devices []Device) int {
	sum := 0
	for _, d := range devices {
		sum += d.Damaged
	}
	return sum
}
