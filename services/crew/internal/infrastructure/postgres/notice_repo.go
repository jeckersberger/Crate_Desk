package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/services/crew/internal/domain"
)

// Der Name aus der Buchungsanfrage springt ein, wenn beim Einteilen keiner bekannt war.
const noticeSelect = `
	SELECT a.id, a.tenant_id, m.user_id, COALESCE(a.notice, ''), a.status,
		COALESCE(a.project_name, (SELECT b.project_name FROM crew_booking_requests b
			WHERE b.assignment_id = a.id AND b.tenant_id = a.tenant_id ORDER BY b.created_at DESC LIMIT 1), ''),
		COALESCE(a.role, ''), COALESCE(to_char(a.start_date, 'YYYY-MM-DD'), ''), COALESCE(to_char(a.end_date, 'YYYY-MM-DD'), ''),
		COALESCE(a.notice_at, a.created_at), a.starts_at, a.ends_at, COALESCE(a.place, '')
	FROM crew_assignments a
	JOIN crew_members m ON m.id = a.crew_member_id AND m.tenant_id = a.tenant_id AND m.is_active AND m.user_id IS NOT NULL`

// NoticeRepo implements domain.NoticeRepository.
type NoticeRepo struct {
	pool *pgxpool.Pool
}

func NewNoticeRepo(pool *pgxpool.Pool) *NoticeRepo {
	return &NoticeRepo{pool: pool}
}

func (r *NoticeRepo) OpenNotices(ctx context.Context, day string) ([]domain.AssignmentNotice, error) {
	// Niemand erreichbar, Einsatz vorbei, Vermerk veraltet oder nie bekannt gewesener
	// Einsatz schon wieder abgesagt: Hier gibt es nichts mehr mitzuteilen.
	if _, err := r.pool.Exec(ctx, `UPDATE crew_assignments a SET notice = NULL, notice_at = NULL
		WHERE a.notice IS NOT NULL AND (
			COALESCE(a.end_date, a.start_date) < $1::date
			OR a.notice_at < NOW() - INTERVAL '7 days'
			OR (a.notice = 'new' AND a.status = 'cancelled')
			OR NOT EXISTS (SELECT 1 FROM crew_members m WHERE m.id = a.crew_member_id AND m.tenant_id = a.tenant_id AND m.is_active AND m.user_id IS NOT NULL))`, day); err != nil {
		return nil, fmt.Errorf("notice_repo: drop outdated: %w", err)
	}
	return r.list(ctx, noticeSelect+` WHERE a.notice IS NOT NULL ORDER BY a.notice_at LIMIT 200`)
}

func (r *NoticeRepo) NoticeSent(ctx context.Context, notice domain.AssignmentNotice) error {
	if _, err := r.pool.Exec(ctx, `UPDATE crew_assignments SET notice = NULL, notice_at = NULL
		WHERE id = $1 AND tenant_id = $2 AND notice_at = $3`, notice.AssignmentID, notice.TenantID, notice.At); err != nil {
		return fmt.Errorf("notice_repo: sent: %w", err)
	}
	return nil
}

func (r *NoticeRepo) Starting(ctx context.Context, day string) ([]domain.AssignmentNotice, error) {
	return r.list(ctx, noticeSelect+` WHERE a.start_date = $1::date + 1 AND a.status IN ('planned', 'confirmed', 'active')
		ORDER BY a.tenant_id, m.user_id, a.created_at, a.id`, day)
}

func (r *NoticeRepo) list(ctx context.Context, query string, args ...any) ([]domain.AssignmentNotice, error) {
	rows, err := r.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("notice_repo: list: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.AssignmentNotice, error) {
		var n domain.AssignmentNotice
		err := row.Scan(&n.AssignmentID, &n.TenantID, &n.UserID, &n.Notice, &n.Status, &n.ProjectName, &n.Role, &n.StartDate, &n.EndDate, &n.At, &n.StartsAt, &n.EndsAt, &n.Place)
		return n, err
	})
	if err != nil {
		return nil, fmt.Errorf("notice_repo: scan: %w", err)
	}
	return items, nil
}

var _ domain.NoticeRepository = (*NoticeRepo)(nil)
