package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/personaldata"
)

// PersonalDataRepo findet und entfernt die Daten eines Crew-Mitglieds, das mit dem
// ausgeschiedenen Benutzer verknüpft ist.
type PersonalDataRepo struct{ pool *pgxpool.Pool }

func NewPersonalDataRepo(pool *pgxpool.Pool) *PersonalDataRepo { return &PersonalDataRepo{pool: pool} }

type personalDataDB interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// member sucht das verknüpfte Crew-Mitglied; uuid.Nil, wenn es keines gibt.
func (r *PersonalDataRepo) member(ctx context.Context, db personalDataDB, tenantID uuid.UUID, s personaldata.Subject, lock string) (uuid.UUID, error) {
	var id uuid.UUID
	if s.UserID == nil {
		return id, nil
	}
	err := db.QueryRow(ctx, `SELECT id FROM crew_members WHERE tenant_id=$1 AND user_id=$2 `+lock, tenantID, *s.UserID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, nil
	}
	return id, err
}

func (r *PersonalDataRepo) open(ctx context.Context, db personalDataDB, tenantID, memberID uuid.UUID) ([]personaldata.Item, error) {
	rows, err := db.Query(ctx, `
		SELECT 'time_entry', id, 'Zeit vom ' || to_char(check_in_time AT TIME ZONE 'Europe/Berlin', 'DD.MM.YYYY'), 'Zeiterfassung läuft noch'
		  FROM time_entries WHERE tenant_id=$1 AND crew_member_id=$2 AND status='active'
		UNION ALL
		SELECT 'assignment', id, concat_ws(' ', COALESCE(NULLIF(project_name,''),'Einsatz'), 'ab ' || to_char(start_date,'DD.MM.YYYY')), 'Einsatz ist noch geplant oder läuft'
		  FROM crew_assignments WHERE tenant_id=$1 AND crew_member_id=$2 AND status IN ('planned','confirmed','active')
		   AND (end_date IS NULL OR end_date >= (NOW() AT TIME ZONE 'Europe/Berlin')::date)
		UNION ALL
		SELECT 'booking_request', id, project_name, 'Anfrage ist noch unbeantwortet'
		  FROM crew_booking_requests WHERE tenant_id=$1 AND crew_member_id=$2 AND status='pending' AND expires_at > NOW()
		LIMIT 100`, tenantID, memberID)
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
	memberID, err := r.member(ctx, r.pool, tenantID, s, "")
	if err != nil || memberID == uuid.Nil {
		return personaldata.Overview{}, err
	}
	items, err := r.open(ctx, r.pool, tenantID, memberID)
	return personaldata.Overview{
		Open: items,
		Removes: []string{
			"Crew-Eintrag: Name, E-Mail, Telefon, Notizen, Fähigkeiten und Stundensatz",
			"Qualifikationen, Verfügbarkeiten und Sperrzeiten",
			"Notizen und Antworten bei Einsätzen und Anfragen",
		},
		Keeps: []string{
			"Einsätze und erfasste Zeiten als Nachweis, ohne Namen",
			"Unveränderliches Änderungsprotokoll der Zeiterfassung, dort mit der E-Mail-Adresse der handelnden Person",
		},
	}, err
}

// Anonymize implements personaldata.Store.
func (r *PersonalDataRepo) Anonymize(ctx context.Context, tenantID uuid.UUID, s personaldata.Subject) error {
	return pgx.BeginFunc(ctx, r.pool, func(tx pgx.Tx) error {
		// Die Sperre lässt neue Zeiten und Einsätze warten: deren Fremdschlüssel braucht diese Zeile.
		memberID, err := r.member(ctx, tx, tenantID, s, "FOR UPDATE")
		if err != nil || memberID == uuid.Nil {
			return err
		}
		items, err := r.open(ctx, tx, tenantID, memberID)
		if err != nil {
			return err
		}
		if len(items) > 0 {
			return personaldata.ErrOpenItems
		}
		for _, statement := range []string{
			`UPDATE crew_members SET first_name='Ehemalige', last_name='Person', email=NULL, phone=NULL, notes=NULL, skills='{}',
				hourly_rate=0, is_active=FALSE, updated_at=NOW() WHERE tenant_id=$1 AND id=$2`,
			`DELETE FROM crew_qualifications WHERE tenant_id=$1 AND crew_member_id=$2`,
			`DELETE FROM crew_availability WHERE tenant_id=$1 AND crew_member_id=$2`,
			`DELETE FROM crew_availability_blocks WHERE tenant_id=$1 AND crew_member_id=$2`,
			`UPDATE crew_assignments SET notes=NULL, response_message=NULL, notice=NULL, notice_at=NULL WHERE tenant_id=$1 AND crew_member_id=$2`,
			// Ohne den Kennwert führt auch ein alter Antwort-Link nicht mehr hierher.
			`UPDATE crew_booking_requests SET crew_member_name='Ehemalige Person', crew_member_email='', message=NULL, response_message=NULL,
				token_hash=uuid_send(gen_random_uuid()) || uuid_send(gen_random_uuid()),
				status=CASE WHEN status='pending' THEN 'expired' ELSE status END WHERE tenant_id=$1 AND crew_member_id=$2`,
		} {
			if _, err := tx.Exec(ctx, statement, tenantID, memberID); err != nil {
				return fmt.Errorf("personal_data_repo: anonymize: %w", err)
			}
		}
		return nil
	})
}

var _ personaldata.Store = (*PersonalDataRepo)(nil)
