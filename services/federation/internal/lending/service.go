package lending

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/rs/zerolog"

	"github.com/jeckersberger/EquipFlow/pkg/common/notify"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/domain"
	"github.com/jeckersberger/EquipFlow/services/federation/internal/peer"
)

// Service runs the loans of all companies of this installation.
type Service struct {
	pool     *pgxpool.Pool
	link     *peer.Link
	services Services
	projects domain.ProjectDirectory
	notices  notify.Sender // nil: no notices
	modules  *modules
	logger   zerolog.Logger

	pause     time.Duration // of the background work
	poll      time.Duration // between two looks at the stock
	afterwork time.Duration // how long a closed loan is still watched
}

// New registers the messages of loans; call it before link.Run.
func New(pool *pgxpool.Pool, link *peer.Link, services Services, projects domain.ProjectDirectory, notices notify.Sender, logger zerolog.Logger) *Service {
	s := &Service{pool: pool, link: link, services: services, projects: projects, notices: notices,
		modules: &modules{auth: services.Auth, known: map[uuid.UUID]moduleState{}}, logger: logger.With().Str("module", "lending").Logger(),
		pause: 3 * time.Second, poll: 30 * time.Second, afterwork: 7 * 24 * time.Hour}
	link.Handle(kindSearch, s.onSearch)
	link.Handle(kindQuote, s.onQuote)
	link.Handle(kindRequest, s.onRequest)
	link.Handle(kindState, s.onState)
	return s
}

// Get returns a loan with its history.
func (s *Service) Get(ctx context.Context, tenant, id uuid.UUID) (*Loan, error) {
	loan, err := load(ctx, s.pool, tenant, id, false)
	if err != nil {
		return nil, err
	}
	loan.Events, err = history(ctx, s.pool, tenant, id)
	return loan, err
}

// Check tells the lender what of an open request is free right now.
func (s *Service) Check(ctx context.Context, tenant, id uuid.UUID) ([]Item, error) {
	loan, err := load(ctx, s.pool, tenant, id, false)
	if err != nil {
		return nil, err
	}
	if loan.Role != roleLender || loan.Status != StatusRequested || loan.Wish == nil || loan.ProjectID != nil || loan.Terms.staff() {
		return nil, errNotNow
	}
	items, _, err := s.assess(ctx, s.pool, tenant, loan.PartnerID, loan.Wish.From, loan.Wish.Until, loan.Wish.Lines)
	return items, err
}

// Entry is a row of the list, which also contains sub-rentals kept by hand.
type Entry struct {
	Source      string     `json:"source"` // loan or manual
	ID          uuid.UUID  `json:"id"`
	Role        string     `json:"role"`
	PartnerID   *uuid.UUID `json:"partner_id"`
	PartnerName string     `json:"partner_name"`
	Title       string     `json:"title"`
	Staff       bool       `json:"staff"`
	Status      string     `json:"status"`
	From        *time.Time `json:"from"`
	Until       *time.Time `json:"until"`
	Total       *int64     `json:"total"`
	ProjectID   *uuid.UUID `json:"project_id"`
	ProjectName string     `json:"project_name"`
	// WishOpen: the lender has to decide. Proposal: the borrower has to.
	WishOpen    bool `json:"wish_open"`
	Proposal    bool `json:"proposal"`
	Undelivered bool `json:"undelivered"`
	Noted       bool `json:"noted"`
	BroughtBack bool `json:"brought_back"`
}

// Filter of the list.
type Filter struct {
	Role    string // empty: both
	Open    *bool
	Project *uuid.UUID
	Search  string // in material, partner and project
	Page    int
	PerPage int
}

const entries = `WITH entries AS (
	SELECT 'loan' AS source,l.id,l.role,l.partner_id,p.partner_name,l.terms->'lines' AS lines,l.status,l.starts_at,l.ends_at,NULL::bigint AS total,l.project_id,l.project_name,
		l.wish IS NOT NULL AS wish,l.proposal IS NOT NULL AS proposal,l.message_id IS NOT NULL AS undelivered,jsonb_array_length(l.notes)>0 AS noted,l.brought_back_at IS NOT NULL AS back,
		l.status NOT IN ('closed','declined','withdrawn') OR (l.role='lender' AND l.project_id IS NOT NULL AND l.status='withdrawn') OR jsonb_array_length(l.notes)>0 AS open,l.updated_at
	FROM federation_loans l JOIN federation_partners p ON p.id=l.partner_id WHERE l.tenant_id=$1
	UNION ALL
	SELECT 'manual',r.id,'borrower',r.partner_id,COALESCE(p.partner_name,''),jsonb_build_array(jsonb_build_object('name',r.item_description,'quantity',r.quantity)),r.status,
		r.start_date::timestamp AT TIME ZONE 'Europe/Berlin',(r.end_date+1)::timestamp AT TIME ZONE 'Europe/Berlin',r.total_cost,r.project_id,r.project_name,
		FALSE,FALSE,FALSE,FALSE,FALSE,r.status NOT IN ('returned','rejected','canceled'),r.updated_at
	FROM federation_requests r LEFT JOIN federation_partners p ON p.id=r.partner_id AND p.tenant_id=r.tenant_id WHERE r.tenant_id=$1
), chosen AS (SELECT * FROM entries WHERE ($2='' OR role=$2) AND ($3::boolean IS NULL OR open=$3) AND ($4::uuid IS NULL OR project_id=$4)
	AND ($5='' OR position(LOWER($5) IN LOWER(partner_name||' '||project_name||' '||jsonb_path_query_array(lines,'$[*].name')::text))>0))
`

// List shows open loans by their beginning and finished ones latest first.
func (s *Service) List(ctx context.Context, tenant uuid.UUID, f Filter) ([]Entry, int64, error) {
	if f.Role != "" && f.Role != roleLender && f.Role != roleBorrower {
		return nil, 0, bad("Ungültiger Filter.")
	}
	if !validText(f.Search, 100, false) {
		return nil, 0, bad("Bitte höchstens 100 Zeichen Suchtext angeben.")
	}
	args := []any{tenant, f.Role, f.Open, f.Project, strings.TrimSpace(f.Search)}
	var total int64
	if err := s.pool.QueryRow(ctx, entries+`SELECT COUNT(*) FROM chosen`, args...).Scan(&total); err != nil {
		return nil, 0, wrap("count", err)
	}
	rows, err := s.pool.Query(ctx, entries+`SELECT source,id,role,partner_id,partner_name,lines,status,starts_at,ends_at,total,project_id,project_name,wish,proposal,undelivered,noted,back
		FROM chosen ORDER BY open DESC,CASE WHEN open THEN starts_at END NULLS LAST,updated_at DESC,id LIMIT $6 OFFSET $7`, append(args, f.PerPage, (f.Page-1)*f.PerPage)...)
	if err != nil {
		return nil, 0, wrap("list", err)
	}
	items, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (e Entry, err error) {
		var terms Terms
		if err = row.Scan(&e.Source, &e.ID, &e.Role, &e.PartnerID, &e.PartnerName, &terms.Lines, &e.Status, &e.From, &e.Until, &e.Total, &e.ProjectID, &e.ProjectName,
			&e.WishOpen, &e.Proposal, &e.Undelivered, &e.Noted, &e.BroughtBack); err != nil {
			return
		}
		e.Title, e.Staff = terms.summary(), terms.staff()
		if e.Source == "loan" {
			e.Total = terms.total()
		}
		return
	})
	if err != nil {
		return nil, 0, fmt.Errorf("lending: list: %w", err)
	}
	return items, total, nil
}
