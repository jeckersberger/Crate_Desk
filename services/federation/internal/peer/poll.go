package peer

import (
	"context"
	"encoding/json"
	stderrors "errors"
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/errors"
)

const (
	pollLease        = 90 * time.Second // longer than one held poll
	pollMessages     = 20
	pollQuestions    = 3 // times maxPayload must fit into one request
	pollMaxResults   = pollMessages + pollQuestions
	longestPollPause = time.Minute
)

// --- The side without an own address ---------------------------------------

// startPolls keeps one long request open to every partner that cannot reach us.
func (l *Link) startPolls(ctx context.Context, running *sync.WaitGroup) error {
	for ctx.Err() == nil {
		conn := &connection{}
		err := l.pool.QueryRow(ctx, `
			UPDATE federation_connections c SET poll_until = NOW() + $1::interval
			WHERE c.partner_id = (
				SELECT d.partner_id FROM federation_connections d
				JOIN federation_partners p ON p.id = d.partner_id JOIN federation_identities i ON i.tenant_id = d.tenant_id
				WHERE d.disconnected_at IS NULL AND p.status = 'active' AND d.peer_address <> '' AND (d.poll_until IS NULL OR d.poll_until < NOW())
				  AND COALESCE(i.address, $2) = '' ORDER BY d.partner_id LIMIT 1 FOR NO KEY UPDATE OF d SKIP LOCKED)
			RETURNING `+connectionColumns, pollLease, l.defaultAddress).Scan(conn.fields()...)
		if stderrors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("peer: claim poll: %w", err)
		}
		running.Go(func() { l.poll(ctx, conn) })
	}
	return nil
}

// poll repeats the long request as long as the connection needs it.
func (l *Link) poll(ctx context.Context, conn *connection) {
	defer func() {
		release, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = l.pool.Exec(release, `UPDATE federation_connections SET poll_until = NULL WHERE partner_id = $1 AND connection_id = $2`, conn.PartnerID, conn.ConnectionID)
	}()
	var report pollRequest
	for failures := 0; ctx.Err() == nil; {
		if !l.stillPolling(ctx, conn) {
			return
		}
		started := time.Now()
		turn, cancel := context.WithTimeout(ctx, l.hold+callTimeout)
		got, err := l.contact(turn, conn, "/poll", report)
		cancel()
		if err != nil || got.Status != statusOK {
			failures++
			select {
			case <-ctx.Done():
			case <-time.After(min(l.backoff(failures), longestPollPause)):
			}
			continue // the report is kept and sent again
		}
		failures, report = 0, l.collect(ctx, conn, got)
		// A partner that answers at once must not keep this server busy.
		pause := 200 * time.Millisecond
		if len(got.Messages)+len(got.Questions) == 0 && time.Since(started) < time.Second {
			pause = time.Second
		}
		select {
		case <-ctx.Done():
		case <-time.After(pause):
		}
	}
}

// stillPolling renews the lease and refreshes the partner's address.
func (l *Link) stillPolling(ctx context.Context, conn *connection) bool {
	err := l.pool.QueryRow(ctx, `
		UPDATE federation_connections c SET poll_until = NOW() + $3::interval
		FROM federation_partners p, federation_identities i
		WHERE c.partner_id = $1 AND c.connection_id = $2 AND c.disconnected_at IS NULL AND c.peer_address <> ''
		  AND p.id = c.partner_id AND p.status = 'active' AND i.tenant_id = c.tenant_id AND COALESCE(i.address, $4) = ''
		RETURNING `+connectionColumns+`, p.partner_name`, conn.PartnerID, conn.ConnectionID, pollLease, l.defaultAddress).
		Scan(append(conn.fields(), &conn.Name)...)
	if err != nil && !stderrors.Is(err, pgx.ErrNoRows) && ctx.Err() == nil {
		l.logger.Warn().Err(err).Msg("renew poll")
	}
	return err == nil
}

// collect processes what a poll brought: questions first, because somebody is
// waiting, then messages in order until the first one that fails.
func (l *Link) collect(ctx context.Context, conn *connection, got *reply) pollRequest {
	var report pollRequest
	for _, question := range got.Questions[:min(len(got.Questions), pollQuestions)] {
		if question.valid() {
			report.Answers = append(report.Answers, l.limited(ctx, conn, question, l.respond))
		}
	}
	for _, m := range got.Messages[:min(len(got.Messages), pollMessages)] {
		outcome := result{ID: m.ID, reply: reply{Status: statusRejected, Text: "Die Nachricht ist unlesbar."}}
		if m.valid() {
			outcome = l.limited(ctx, conn, m, l.receive)
		}
		report.Results = append(report.Results, outcome)
		if outcome.Status != statusOK && outcome.Status != statusRejected {
			break
		}
	}
	return report
}

func (l *Link) limited(ctx context.Context, conn *connection, m message, work func(context.Context, *connection, message) reply) result {
	ctx, cancel := context.WithTimeout(ctx, messageTimeout)
	defer cancel()
	return result{ID: m.ID, reply: work(ctx, conn, m)}
}

// --- The reachable side ----------------------------------------------------

// servePoll stores the results of the previous round and holds the request
// until there is something to hand out or the time is up.
func (l *Link) servePoll(w http.ResponseWriter, r *http.Request, c *caller) {
	var report pollRequest
	if json.Unmarshal(c.body, &report) != nil || len(report.Results)+len(report.Answers) > pollMaxResults {
		l.answer(w, c, reply{Status: statusRejected})
		return
	}
	ctx, done := l.polls.begin(r.Context(), c.conn.PartnerID)
	defer done()
	if err := l.storeReport(ctx, c.conn, report); err != nil {
		l.serverError(w, err)
		return
	}
	// The server's own limits are shorter than the hold.
	control, limit := http.NewResponseController(w), time.Now().Add(l.hold+callTimeout)
	if err := stderrors.Join(control.SetReadDeadline(limit), control.SetWriteDeadline(limit)); err != nil {
		l.logger.Warn().Err(err).Msg("extend poll")
	}
	end := time.NewTimer(l.hold)
	defer end.Stop()
	look := time.NewTicker(time.Second)
	defer look.Stop()
	for open := true; ; {
		rung := l.questions.wait(c.conn.PartnerID)
		batch, connected, err := l.pickUp(ctx, c.conn)
		if err != nil {
			l.serverError(w, err)
			return
		}
		if !connected {
			errors.HandleError(w, errRejected) // the next poll learns the reason
			return
		}
		if !open || len(batch.Messages)+len(batch.Questions) > 0 {
			l.answer(w, c, batch)
			return
		}
		select {
		case <-rung:
		case <-look.C:
		case <-end.C:
			open = false
		case <-l.stop:
			open = false
		case <-ctx.Done():
			errors.HandleError(w, errTooMany) // replaced by a newer poll
			return
		}
	}
}

// pickUp returns waiting questions and messages. Questions are handed out once;
// messages stay until the partner confirms them.
func (l *Link) pickUp(ctx context.Context, conn *connection) (batch reply, connected bool, err error) {
	batch.Status = statusOK
	current, err := l.connection(ctx, conn.TenantID, conn.PartnerID)
	if stderrors.Is(err, ErrNotConnected) || stderrors.Is(err, ErrPartnerPaused) || (err == nil && current.ConnectionID != conn.ConnectionID) {
		return batch, false, nil
	}
	if err != nil {
		return batch, false, err
	}
	rows, err := l.pool.Query(ctx, `
		UPDATE federation_questions SET taken_at = NOW() WHERE id IN (
			SELECT id FROM federation_questions WHERE partner_id = $1 AND connection_id = $2 AND taken_at IS NULL AND expires_at > NOW()
			ORDER BY created_at LIMIT $3 FOR UPDATE SKIP LOCKED)
		RETURNING id, kind, payload`, conn.PartnerID, conn.ConnectionID, pollQuestions)
	if err != nil {
		return batch, false, err
	}
	batch.Questions, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (message, error) {
		var m message
		return m, row.Scan(&m.ID, &m.Kind, &m.Payload)
	})
	if err != nil {
		return batch, false, err
	}
	batch.Messages, err = l.waiting(ctx, conn, pollMessages)
	return batch, true, err
}

func (l *Link) storeReport(ctx context.Context, conn *connection, report pollRequest) error {
	for _, one := range report.Results {
		if _, err := l.settle(ctx, conn, one.ID, one.reply); err != nil {
			return err
		}
	}
	for _, one := range report.Answers {
		if len(one.Answer) > maxPayload {
			one.reply = reply{Status: statusFailed}
		}
		raw, err := encode(one.reply)
		if err != nil {
			return err
		}
		if _, err := l.pool.Exec(ctx, `UPDATE federation_questions SET answer = $4 WHERE id = $1 AND partner_id = $2 AND connection_id = $3 AND answer IS NULL`,
			one.ID, conn.PartnerID, conn.ConnectionID, string(raw)); err != nil {
			return err
		}
		l.answers.ring(one.ID)
	}
	return nil
}

// askPoller puts a question where the partner's next poll finds it.
func (l *Link) askPoller(ctx context.Context, conn *connection, question message) (*reply, error) {
	own, err := l.identity(ctx, conn.TenantID)
	if err != nil {
		return nil, err
	}
	if l.address(own) == "" {
		return nil, &linkError{text: l.client.addressProblem("")}
	}
	if time.Since(conn.LastSeen) > pollSilence {
		return nil, ErrUnreachable
	}
	if _, err := l.pool.Exec(ctx, `
		INSERT INTO federation_questions (id, tenant_id, partner_id, connection_id, kind, payload, expires_at)
		VALUES ($1, $2, $3, $4, $5, $6, NOW() + $7::interval)`,
		question.ID, conn.TenantID, conn.PartnerID, conn.ConnectionID, question.Kind, string(question.Payload), callTimeout); err != nil {
		return nil, fmt.Errorf("peer: store question: %w", err)
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_, _ = l.pool.Exec(cleanup, `DELETE FROM federation_questions WHERE id = $1`, question.ID)
		l.answers.ring(question.ID)
	}()
	l.questions.ring(conn.PartnerID)
	look := time.NewTicker(time.Second)
	defer look.Stop()
	for {
		rung := l.answers.wait(question.ID)
		var raw []byte
		err := l.pool.QueryRow(ctx, `SELECT answer FROM federation_questions WHERE id = $1`, question.ID).Scan(&raw)
		if err != nil {
			return nil, ErrUnreachable // time is up, or the connection was ended
		}
		if raw != nil {
			got := &reply{}
			if err := json.Unmarshal(raw, got); err != nil {
				return nil, ErrUnreachable
			}
			got.Text = cleanText(got.Text, 500)
			return got, nil
		}
		select {
		case <-ctx.Done():
			return nil, ErrUnreachable
		case <-rung:
		case <-look.C:
		}
	}
}
