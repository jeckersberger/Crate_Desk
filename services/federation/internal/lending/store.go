package lending

import (
	"context"
	stderrors "errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
)

const loanSelect = `SELECT l.tenant_id,l.id,l.role,l.partner_id,p.partner_name,l.status,l.terms,l.wish,l.proposal,l.asked,l.devices,l.crew,l.notes,l.message,l.answer,
		l.project_id,l.project_name,l.quote_id,l.attempt,l.revision,l.request_version,l.state_version,l.pending,l.message_id,l.message_id IS NOT NULL,l.outgoing,
		l.brought_back_at,l.closed_at,l.due_at,l.created_by,l.created_at,l.updated_at,
		p.status='active' AND EXISTS(SELECT 1 FROM federation_connections c WHERE c.partner_id=l.partner_id AND c.disconnected_at IS NULL)
	FROM federation_loans l JOIN federation_partners p ON p.id=l.partner_id `

func scanLoan(row pgx.CollectableRow) (*Loan, error) {
	l := &Loan{}
	err := row.Scan(&l.TenantID, &l.ID, &l.Role, &l.PartnerID, &l.PartnerName, &l.Status, &l.Terms, &l.Wish, &l.Proposal, &l.Asked, &l.Devices, &l.Crew, &l.Notes, &l.Message, &l.Answer,
		&l.ProjectID, &l.ProjectName, &l.QuoteID, &l.Attempt, &l.Revision, &l.RequestVersion, &l.StateVersion, &l.Pending, &l.MessageID, &l.Undelivered, &l.outgoing,
		&l.BroughtBackAt, &l.ClosedAt, &l.DueAt, &l.CreatedBy, &l.CreatedAt, &l.UpdatedAt, &l.Connected)
	return l, err
}

// load reads a loan of the company; lock keeps it until the transaction ends.
func load(ctx context.Context, db database.DBTX, tenant, id uuid.UUID, lock bool) (*Loan, error) {
	suffix := ""
	if lock {
		suffix = " FOR UPDATE OF l"
	}
	rows, err := db.Query(ctx, loanSelect+`WHERE l.tenant_id=$1 AND l.id=$2`+suffix, tenant, id)
	if err != nil {
		return nil, fmt.Errorf("lending: load: %w", err)
	}
	loan, err := pgx.CollectExactlyOneRow(rows, scanLoan)
	if stderrors.Is(err, pgx.ErrNoRows) {
		return nil, errLoanNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("lending: load: %w", err)
	}
	return loan, nil
}

func insert(ctx context.Context, tx pgx.Tx, l *Loan) error {
	_, err := tx.Exec(ctx, `INSERT INTO federation_loans(tenant_id,id,role,partner_id,status,starts_at,ends_at,terms,project_id,project_name,created_by)
		VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		l.TenantID, l.ID, l.Role, l.PartnerID, l.Status, l.Terms.From, l.Terms.Until, l.Terms, l.ProjectID, l.ProjectName, l.CreatedBy)
	if err != nil {
		return fmt.Errorf("lending: insert: %w", err)
	}
	return nil
}

// save writes everything that can change. The row must be locked.
func save(ctx context.Context, tx pgx.Tx, l *Loan) error {
	if l.Devices == nil {
		l.Devices = []Device{}
	}
	if l.Crew == nil {
		l.Crew = []Placed{}
	}
	if l.Asked == nil {
		l.Asked = []Terms{}
	}
	if l.Notes == nil {
		l.Notes = []string{}
	}
	err := tx.QueryRow(ctx, `UPDATE federation_loans SET status=$3,starts_at=$4,ends_at=$5,terms=$6,wish=$7,proposal=$8,devices=$9,notes=$10,message=$11,answer=$12,
			project_id=$13,project_name=$14,quote_id=$15,attempt=$16,request_version=$17,state_version=$18,pending=$19,message_id=$20,outgoing=$21::json,
			brought_back_at=$22,closed_at=$23,due_at=$24,asked=$25,crew=$26,revision=revision+1,updated_at=NOW()
		WHERE tenant_id=$1 AND id=$2 RETURNING revision,updated_at`,
		l.TenantID, l.ID, l.Status, l.Terms.From, l.Terms.Until, l.Terms, l.Wish, l.Proposal, l.Devices, l.Notes, l.Message, l.Answer,
		l.ProjectID, l.ProjectName, l.QuoteID, l.Attempt, l.RequestVersion, l.StateVersion, l.Pending, l.MessageID, nullText(l.outgoing),
		l.BroughtBackAt, l.ClosedAt, l.DueAt, l.Asked, l.Crew).Scan(&l.Revision, &l.UpdatedAt)
	if err != nil {
		return fmt.Errorf("lending: save: %w", err)
	}
	return nil
}

func nullText(raw []byte) *string {
	if len(raw) == 0 {
		return nil
	}
	text := string(raw)
	return &text
}

// record adds an entry to the history. A notice is the title of a message to the
// own staff, empty for none.
func record(ctx context.Context, tx pgx.Tx, l *Loan, actor, text, note, notice string) error {
	_, err := tx.Exec(ctx, `INSERT INTO federation_loan_events(tenant_id,loan_id,actor_name,text,note,notice,notice_at)
		VALUES($1,$2,$3,$4,$5,NULLIF($6,''),CASE WHEN $6<>'' THEN NOW() END)`, l.TenantID, l.ID, actor, text, note, notice)
	if err != nil {
		return fmt.Errorf("lending: record: %w", err)
	}
	return nil
}

func history(ctx context.Context, db database.DBTX, tenant, id uuid.UUID) ([]Event, error) {
	rows, err := db.Query(ctx, `SELECT actor_name,text,note,created_at FROM federation_loan_events WHERE tenant_id=$1 AND loan_id=$2 ORDER BY seq DESC LIMIT 200`, tenant, id)
	if err != nil {
		return nil, fmt.Errorf("lending: history: %w", err)
	}
	events, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Event])
	if err != nil {
		return nil, fmt.Errorf("lending: history: %w", err)
	}
	return events, nil
}
