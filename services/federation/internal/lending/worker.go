package lending

import (
	"context"
	stderrors "errors"
	"reflect"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
)

const (
	batch = 20
	// lease keeps other processes away while a loan is worked on.
	lease = 2 * time.Minute
	// retrySoon after a failure or while something still has to be returned here.
	retrySoon = time.Minute
)

// Run does the work that must not depend on a person or on the partner being
// reachable. Several processes may run at the same time.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(s.pause)
	defer ticker.Stop()
	for {
		s.Tick(ctx)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// Tick does everything that is due once.
func (s *Service) Tick(ctx context.Context) {
	for what, work := range map[string]func(context.Context) error{"settle messages": s.settle, "compare loans with the stock": s.compare, "send notices": s.notify} {
		if err := work(ctx); err != nil && ctx.Err() == nil {
			s.logger.Warn().Err(err).Msg("failed to " + what + ", will be repeated")
		}
	}
}

type key struct{ Tenant, ID uuid.UUID }

func (s *Service) keys(ctx context.Context, sql string, args ...any) ([]key, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, wrap("keys", err)
	}
	keys, err := pgx.CollectRows(rows, pgx.RowToStructByPos[key])
	return keys, wrap("keys", err)
}

// settle looks after messages that were delivered, refused, or lost with an old
// connection.
func (s *Service) settle(ctx context.Context) error {
	keys, err := s.keys(ctx, `SELECT l.tenant_id,l.id FROM federation_loans l LEFT JOIN federation_outbox o ON o.id=l.message_id
		WHERE l.message_id IS NOT NULL AND (o.outcome IN ('delivered','rejected') OR (o.id IS NULL OR o.outcome='discarded') AND EXISTS(
			SELECT 1 FROM federation_connections c JOIN federation_partners p ON p.id=c.partner_id WHERE c.partner_id=l.partner_id AND c.disconnected_at IS NULL AND p.status='active'))
		ORDER BY l.updated_at LIMIT 100`)
	for _, k := range keys {
		err = stderrors.Join(err, database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
			loan, err := load(ctx, tx, k.Tenant, k.ID, true)
			if err != nil || loan.MessageID == nil {
				return err
			}
			var outcome, note string
			err = tx.QueryRow(ctx, `SELECT outcome,note FROM federation_outbox WHERE id=$1`, loan.MessageID).Scan(&outcome, &note)
			if err != nil && !stderrors.Is(err, pgx.ErrNoRows) {
				return err
			}
			switch outcome {
			case "delivered":
				// Nothing changed for people; the revision stays for open forms.
				_, err := tx.Exec(ctx, `UPDATE federation_loans SET message_id=NULL WHERE tenant_id=$1 AND id=$2`, loan.TenantID, loan.ID)
				return wrap("delivered", err)
			case "rejected":
				loan.MessageID = nil
				if err := s.refused(ctx, tx, loan, note); err != nil {
					return err
				}
			case "discarded", "":
				if err == nil && outcome == "" || !loan.Connected || len(loan.outgoing) == 0 {
					return nil // still on its way
				}
				kind := kindRequest
				if loan.Role == roleLender {
					kind = kindState
				}
				id, err := s.link.Send(ctx, tx, loan.partner(), kind, jsonText(loan.outgoing))
				if err != nil {
					return err
				}
				loan.MessageID = &id
			}
			return save(ctx, tx, loan)
		}))
	}
	return err
}

type jsonText []byte

func (t jsonText) MarshalJSON() ([]byte, error) { return t, nil }

// refused tells the own people that the partner did not accept a message.
func (s *Service) refused(ctx context.Context, tx pgx.Tx, loan *Loan, note string) error {
	if loan.Role == roleLender {
		return record(ctx, tx, loan, "", "Der Partner konnte den letzten Stand nicht übernehmen", note, loan.either(loan.PartnerName+": Leihe nicht übernommen", loan.PartnerName+": Personalanfrage nicht übernommen"))
	}
	loan.Pending = ""
	if loan.Status == StatusRequested {
		loan.finish(StatusDeclined)
		loan.Answer = note
		return record(ctx, tx, loan, "", "Nicht angenommen", note, loan.either(loan.PartnerName+" hat die Leihe nicht angenommen", loan.PartnerName+" hat die Personalanfrage nicht angenommen"))
	}
	loan.Wish = nil
	return record(ctx, tx, loan, "", "Der Partner hat Ihre Nachricht nicht angenommen", note, loan.PartnerName+" hat Ihre Nachricht nicht angenommen")
}

// compare brings loans and stock in line: the lender looks at the scanner work of
// its project, the borrower takes the reported devices into its own stock.
func (s *Service) compare(ctx context.Context) error {
	keys, err := s.keys(ctx, `UPDATE federation_loans SET due_at=NOW()+$1::interval WHERE (tenant_id,id) IN (
		SELECT tenant_id,id FROM federation_loans WHERE due_at<=NOW() ORDER BY due_at LIMIT $2 FOR UPDATE SKIP LOCKED) RETURNING tenant_id,id`, lease, batch)
	for _, k := range keys {
		loan, one := load(ctx, s.pool, k.Tenant, k.ID, false)
		if one == nil && loan.Role == roleLender {
			one = s.watch(ctx, loan)
		} else if one == nil {
			one = s.receiveDevices(ctx, loan)
		}
		if one != nil {
			_, late := s.pool.Exec(ctx, `UPDATE federation_loans SET due_at=NOW()+$3::interval WHERE tenant_id=$1 AND id=$2`, k.Tenant, k.ID, retrySoon)
			err = stderrors.Join(err, one, late)
		}
	}
	return err
}

// watch reports what was issued, returned or swapped since the last look.
func (s *Service) watch(ctx context.Context, seen *Loan) error {
	if seen.ProjectID == nil || seen.Status == StatusRequested || seen.Status == StatusDeclined || seen.Status == StatusWithdrawn {
		_, err := s.pool.Exec(ctx, `UPDATE federation_loans SET due_at=NULL WHERE tenant_id=$1 AND id=$2 AND revision=$3`, seen.TenantID, seen.ID, seen.Revision)
		return wrap("watch", err)
	}
	if seen.Terms.staff() {
		return s.over(ctx, seen)
	}
	devices, err := s.services.lent(ctx, seen.TenantID, *seen.ProjectID)
	if err != nil {
		return err
	}
	return database.WithTx(ctx, s.pool, func(tx pgx.Tx) error {
		loan, err := load(ctx, tx, seen.TenantID, seen.ID, true)
		if err != nil || loan.Revision != seen.Revision {
			return err // changed in the meantime; it is due again soon
		}
		now := time.Now()
		reported, missing, extra := match(loan.ID, loan.Terms, devices)
		if len(reported) > maxDevices {
			reported, missing = loan.Devices, []string{"zu viele einzelne Geräte"}
		}
		notes, status := stockNotes(missing, extra), progress(reported, loan.Terms.Until.Before(now))
		next := now.Add(s.poll)
		var due *time.Time = &next
		if status == StatusClosed && loan.ClosedAt != nil && now.Sub(*loan.ClosedAt) > s.afterwork {
			due = nil
		}
		if sameDevices(reported, loan.Devices) && status == loan.Status {
			// Nothing the partner has to know; the revision stays for open forms.
			_, err := tx.Exec(ctx, `UPDATE federation_loans SET due_at=$3,notes=$4 WHERE tenant_id=$1 AND id=$2`, loan.TenantID, loan.ID, due, notes)
			return wrap("watch", err)
		}
		text := moved(loan.Devices, reported)
		if text == "" {
			text = "Geräteliste aktualisiert"
		}
		if status == StatusClosed && loan.Status != StatusClosed {
			text = join(text, "Leihe abgeschlossen")
			loan.ClosedAt = &now
		} else if status != StatusClosed {
			loan.ClosedAt = nil
		}
		loan.Devices, loan.Notes, loan.Status, loan.DueAt = reported, notes, status, due
		if err := record(ctx, tx, loan, "", text, "", ""); err != nil {
			return err
		}
		return s.report(ctx, tx, loan, eventProgress, "")
	})
}

func sameDevices(a, b []Device) bool {
	return len(a) == 0 && len(b) == 0 || reflect.DeepEqual(a, b)
}

// receiveDevices brings the own stock in line with the last reported state.
func (s *Service) receiveDevices(ctx context.Context, loan *Loan) error {
	if loan.ProjectID == nil || loan.CreatedBy == nil || loan.Terms.staff() {
		return nil
	}
	req := syncRequest{TenantID: loan.TenantID, ActorID: *loan.CreatedBy, LoanID: loan.ID, Partner: loan.PartnerName, ProjectID: *loan.ProjectID, From: loan.Terms.From, Until: loan.Terms.Until, Devices: []syncDevice{}}
	for _, d := range loan.Devices {
		req.Devices = append(req.Devices, syncDevice{SourceID: d.ID, Name: d.Name, Unit: d.Unit, Quantity: d.Quantity, Barcode: d.Barcode, RFID: d.RFID, Serial: d.Serial,
			Back: d.Back >= d.Quantity || loan.Status == StatusClosed})
	}
	devices, err := s.services.sync(ctx, req)
	if err != nil {
		return err
	}
	notes := []string{}
	for _, d := range devices {
		if d.Note != "" && len(notes) < 20 {
			notes = append(notes, d.Name+": "+d.Note)
		}
	}
	var due *time.Time
	if len(notes) > 0 {
		next := time.Now().Add(retrySoon) // until people have dealt with it
		due = &next
	}
	// Whatever changed in the meantime, by the partner or by the own people, still
	// has to reach the stock, even if another process has already looked at it.
	_, err = s.pool.Exec(ctx, `UPDATE federation_loans SET notes=CASE WHEN revision=$3 THEN $4 ELSE notes END,due_at=CASE WHEN revision=$3 THEN $5 ELSE NOW() END
		WHERE tenant_id=$1 AND id=$2`, loan.TenantID, loan.ID, loan.Revision, notes, due)
	return wrap("notes", err)
}

// NoticeType is the switch of the notification-service for all notices about loans.
const NoticeType = "partner_loans"

// notify hands over the notices of the history.
func (s *Service) notify(ctx context.Context) error {
	if s.notices == nil {
		return nil
	}
	rows, err := s.pool.Query(ctx, `UPDATE federation_loan_events e SET notice_at=NOW()+interval '1 minute' FROM federation_loans l WHERE l.tenant_id=e.tenant_id AND l.id=e.loan_id AND e.id IN (
			SELECT id FROM federation_loan_events WHERE notice IS NOT NULL AND notice_at<=NOW() ORDER BY notice_at LIMIT 50 FOR UPDATE SKIP LOCKED)
		RETURNING e.id,e.tenant_id,e.loan_id,e.notice,CASE WHEN e.note<>'' THEN e.text||E'\n'||e.note ELSE e.text END`)
	if err != nil {
		return wrap("notices", err)
	}
	messages, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (m notify.Message, err error) {
		m.Type, m.ReferenceType = NoticeType, "federation_loan"
		m.ReferenceID = &uuid.UUID{}
		err = row.Scan(&m.ID, &m.TenantID, m.ReferenceID, &m.Title, &m.Text)
		return
	})
	if err != nil {
		return wrap("notices", err)
	}
	for _, m := range messages {
		if err := s.notices.Send(ctx, m); err != nil {
			return err
		}
		if _, err := s.pool.Exec(ctx, `UPDATE federation_loan_events SET notice=NULL,notice_at=NULL WHERE id=$1`, m.ID); err != nil {
			return wrap("notices", err)
		}
	}
	return nil
}
