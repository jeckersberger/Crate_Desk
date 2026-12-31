package postgres

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/personaldata"
)

// PersonalDataRepo findet und entfernt Personendaten in Projekten und Aufgaben.
type PersonalDataRepo struct{ pool *pgxpool.Pool }

func NewPersonalDataRepo(pool *pgxpool.Pool) *PersonalDataRepo { return &PersonalDataRepo{pool: pool} }

// Abgerechnete, archivierte und stornierte Projekte sind erledigt.
const projectFinished = `status IN ('invoiced','archived','cancelled')`

// Ein Ansprechpartner steht in Projekten nur mit Namen und E-Mail-Adresse.
const contactMatch = `(lower(btrim(contact_name))=lower(btrim($3::text)) OR ($4::text<>'' AND lower(btrim(contact_email))=lower(btrim($4::text))))`

type personalDataDB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

func (r *PersonalDataRepo) open(ctx context.Context, db personalDataDB, tenantID uuid.UUID, s personaldata.Subject) ([]personaldata.Item, error) {
	query, args := `
		SELECT 'project', id, concat_ws(' ', NULLIF(project_number,''), name),
		       CASE status WHEN 'completed' THEN 'Noch nicht abgerechnet' ELSE 'Projekt läuft noch' END
		  FROM projects WHERE tenant_id=$1 AND customer_id=$2 AND NOT COALESCE(`+projectFinished+`,false)
		UNION ALL
		SELECT 'task', id, title, 'Aufgabe ist noch offen' FROM tasks WHERE tenant_id=$1 AND customer_id=$2 AND status<>'done'
		LIMIT 100`, []any{tenantID, s.CustomerID}
	switch {
	case s.UserID != nil:
		query, args = `SELECT 'task', id, title, 'Aufgabe ist noch zugewiesen' FROM tasks WHERE tenant_id=$1 AND assignee_id=$2 AND status<>'done' LIMIT 100`, []any{tenantID, *s.UserID}
	case s.Contact != nil:
		query, args = `
			SELECT 'project', id, concat_ws(' ', NULLIF(project_number,''), name), 'Ansprechpartner in einem laufenden Projekt'
			  FROM projects WHERE tenant_id=$1 AND customer_id=$2 AND NOT COALESCE(`+projectFinished+`,false) AND `+contactMatch+` LIMIT 100`,
			[]any{tenantID, s.CustomerID, s.Contact.Name, s.Contact.Email}
	}
	rows, err := db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("personal_data_repo: open: %w", err)
	}
	items, err := pgx.CollectRows(rows, pgx.RowToStructByPos[personaldata.Item])
	if err != nil {
		return nil, fmt.Errorf("personal_data_repo: open: %w", err)
	}
	return items, nil
}

// Preview implements personaldata.Store.
func (r *PersonalDataRepo) Preview(ctx context.Context, tenantID uuid.UUID, s personaldata.Subject) (personaldata.Overview, error) {
	var result personaldata.Overview
	items, err := r.open(ctx, r.pool, tenantID, s)
	if err != nil {
		return result, err
	}
	result.Open = items
	if s.UserID != nil {
		result.Removes = []string{"Name in erledigten Aufgaben (zugewiesen, angelegt, erledigt)"}
		return result, nil
	}
	where, args := `tenant_id=$1 AND customer_id=$2`, []any{tenantID, s.CustomerID}
	if s.Contact != nil {
		where, args = where+` AND `+contactMatch, append(args, s.Contact.Name, s.Contact.Email)
	}
	rows, err := r.pool.Query(ctx, `SELECT name FROM projects WHERE `+where+` ORDER BY created_at DESC, id LIMIT 100`, args...)
	if err != nil {
		return result, fmt.Errorf("personal_data_repo: names: %w", err)
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return result, fmt.Errorf("personal_data_repo: names: %w", err)
	}
	if len(names) > 0 {
		if s.Contact != nil {
			result.Removes = append(result.Removes, fmt.Sprintf("Name, E-Mail und Telefon in %d abgeschlossenen Projekten", len(names)))
		} else {
			result.Removes = append(result.Removes, fmt.Sprintf("Ansprechpartner, Veranstaltungsort, Beschreibung und Notizen in %d abgeschlossenen Projekten", len(names)))
			for _, name := range names {
				result.Keeps = append(result.Keeps, "Projektname „"+name+"“ – bitte vorher umbenennen, falls er einen Personennamen enthält")
			}
		}
	}
	if s.Contact == nil {
		result.Removes = append(result.Removes, "Kundenname in erledigten Aufgaben")
		result.Keeps = append(result.Keeps, "Titel und Beschreibung erledigter Aufgaben")
	}
	return result, nil
}

// Anonymize implements personaldata.Store.
func (r *PersonalDataRepo) Anonymize(ctx context.Context, tenantID uuid.UUID, s personaldata.Subject) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		if s.CustomerID != nil {
			// Statusänderungen dieser Projekte warten, bis die Prüfung und das Entfernen fertig sind.
			if _, err := tx.Exec(ctx, `SELECT id FROM projects WHERE tenant_id=$1 AND customer_id=$2 ORDER BY id FOR UPDATE`, tenantID, *s.CustomerID); err != nil {
				return fmt.Errorf("personal_data_repo: lock: %w", err)
			}
		}
		items, err := r.open(ctx, tx, tenantID, s)
		if err != nil {
			return err
		}
		if len(items) > 0 {
			return personaldata.ErrOpenItems
		}
		var statements []string
		args := []any{tenantID}
		switch {
		case s.UserID != nil:
			args = append(args, *s.UserID, personaldata.FormerPerson)
			statements = []string{`UPDATE tasks SET
				assignee_name=CASE WHEN assignee_id=$2 AND assignee_name<>'' THEN $3 ELSE assignee_name END,
				created_by_name=CASE WHEN created_by=$2 AND created_by_name<>'' THEN $3 ELSE created_by_name END,
				completed_by_name=CASE WHEN completed_by=$2 AND completed_by_name<>'' THEN $3 ELSE completed_by_name END
				WHERE tenant_id=$1 AND (assignee_id=$2 OR created_by=$2 OR completed_by=$2)`}
		case s.Contact != nil:
			args = append(args, *s.CustomerID, s.Contact.Name, s.Contact.Email)
			statements = []string{`UPDATE projects SET contact_name=NULL, contact_email=NULL, contact_phone=NULL
				WHERE tenant_id=$1 AND customer_id=$2 AND ` + contactMatch}
		default:
			args = append(args, *s.CustomerID)
			statements = []string{
				`UPDATE projects SET contact_name=NULL, contact_email=NULL, contact_phone=NULL, venue_name=NULL, venue_address=NULL,
					venue_lat=NULL, venue_lng=NULL, description=NULL, notes=NULL WHERE tenant_id=$1 AND customer_id=$2`,
				`UPDATE tasks SET customer_name='' WHERE tenant_id=$1 AND customer_id=$2`,
			}
		}
		for _, statement := range statements {
			if _, err := tx.Exec(ctx, statement, args...); err != nil {
				return fmt.Errorf("personal_data_repo: anonymize: %w", err)
			}
		}
		return nil
	})
}

var _ personaldata.Store = (*PersonalDataRepo)(nil)
