package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// LayoutRepo speichert die Gestaltung der Belege.
type LayoutRepo struct{ db database.DBTX }

// optional macht aus "nicht gefunden" ein leeres Ergebnis.
func optional[T any](value *T, err error) (*T, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, translate(err)
	}
	return value, nil
}

func (r *LayoutRepo) Get(ctx context.Context, tenantID uuid.UUID) (*domain.LayoutRecord, error) {
	record := &domain.LayoutRecord{}
	err := r.db.QueryRow(ctx, `SELECT revision, settings, updated_at FROM document_layouts WHERE tenant_id=$1`, tenantID).Scan(&record.Revision, &record.Settings, &record.UpdatedAt)
	return optional(record, err)
}

func (r *LayoutRepo) Save(ctx context.Context, tenantID, userID uuid.UUID, revision int64, settings json.RawMessage) (*domain.LayoutRecord, error) {
	record := &domain.LayoutRecord{Settings: settings}
	query := `UPDATE document_layouts SET revision=revision+1, settings=$3, updated_by=$4, updated_at=NOW()
		WHERE tenant_id=$1 AND revision=$2 RETURNING revision, updated_at`
	if revision == 0 {
		query = `INSERT INTO document_layouts (tenant_id, revision, settings, updated_by) VALUES ($1,$2+1,$3,$4)
			ON CONFLICT (tenant_id) DO NOTHING RETURNING revision, updated_at`
	}
	err := r.db.QueryRow(ctx, query, tenantID, revision, settings, userID).Scan(&record.Revision, &record.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperrors.ErrConflict
	}
	return record, translate(err)
}

func (r *LayoutRepo) Freeze(ctx context.Context, tenantID, documentID uuid.UUID, kind string, snapshot *domain.LayoutSnapshot) error {
	raw, err := json.Marshal(snapshot)
	if err != nil {
		return fmt.Errorf("encode layout snapshot: %w", err)
	}
	if snapshot.LogoID != "" {
		if _, err := r.db.Exec(ctx, `INSERT INTO document_logos (tenant_id, logo_id, image) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, tenantID, snapshot.LogoID, snapshot.Logo); err != nil {
			return translate(err)
		}
	}
	return exec(ctx, r.db, `INSERT INTO document_snapshots (tenant_id, document_id, kind, layout_revision, logo_id, layout) VALUES ($1,$2,$3,$4,$5,$6)`,
		tenantID, documentID, kind, snapshot.Revision, nilIfEmpty(snapshot.LogoID), raw)
}

func (r *LayoutRepo) Frozen(ctx context.Context, tenantID, documentID uuid.UUID) (*domain.LayoutSnapshot, error) {
	var raw, logo []byte
	err := r.db.QueryRow(ctx, `SELECT s.layout, l.image FROM document_snapshots s
		LEFT JOIN document_logos l ON l.tenant_id=s.tenant_id AND l.logo_id=s.logo_id
		WHERE s.tenant_id=$1 AND s.document_id=$2`, tenantID, documentID).Scan(&raw, &logo)
	if found, err := optional(&raw, err); err != nil || found == nil {
		return nil, err
	}
	snapshot := &domain.LayoutSnapshot{Logo: logo}
	if err := json.Unmarshal(raw, snapshot); err != nil {
		return nil, fmt.Errorf("decode layout snapshot: %w", err)
	}
	return snapshot, nil
}

func (r *LayoutRepo) Unfreeze(ctx context.Context, tenantID, documentID uuid.UUID) error {
	_, err := r.db.Exec(ctx, `DELETE FROM document_snapshots WHERE tenant_id=$1 AND document_id=$2 AND kind='quote'`, tenantID, documentID)
	return translate(err)
}

func (r *LayoutRepo) SaveAuthor(ctx context.Context, tenantID, documentID uuid.UUID, author domain.Contact) error {
	_, err := r.db.Exec(ctx, `INSERT INTO document_authors (tenant_id, document_id, name, phone, email) VALUES ($1,$2,$3,$4,$5) ON CONFLICT DO NOTHING`,
		tenantID, documentID, author.Name, author.Phone, author.Email)
	return translate(err)
}

func (r *LayoutRepo) Author(ctx context.Context, tenantID, documentID uuid.UUID) (*domain.Contact, error) {
	author := &domain.Contact{}
	err := r.db.QueryRow(ctx, `SELECT name, phone, email FROM document_authors WHERE tenant_id=$1 AND document_id=$2`, tenantID, documentID).Scan(&author.Name, &author.Phone, &author.Email)
	return optional(author, err)
}

func (r *LayoutRepo) SaveLetter(ctx context.Context, tenantID, dunningID uuid.UUID, pdf []byte) error {
	return exec(ctx, r.db, `INSERT INTO dunning_letters (dunning_id, tenant_id, pdf) SELECT id, tenant_id, $3 FROM dunning_entries WHERE id=$1 AND tenant_id=$2`, dunningID, tenantID, pdf)
}

func (r *LayoutRepo) Letter(ctx context.Context, tenantID, dunningID uuid.UUID) ([]byte, error) {
	var pdf []byte
	found, err := optional(&pdf, r.db.QueryRow(ctx, `SELECT pdf FROM dunning_letters WHERE dunning_id=$1 AND tenant_id=$2`, dunningID, tenantID).Scan(&pdf))
	if err != nil || found == nil {
		return nil, err
	}
	return pdf, nil
}

const documentSelect = `SELECT id, tenant_id, kind, number, TO_CHAR(document_date,'YYYY-MM-DD'), customer_name, quote_id, project_id, packlist_id, request_id, created_by, created_at,
	mail.sent_at, COALESCE(mail.sent_to,'') FROM business_documents
	LEFT JOIN LATERAL (SELECT m.sent_at, m.sent_to FROM business_document_mails m WHERE m.document_id=business_documents.id AND m.tenant_id=business_documents.tenant_id
		ORDER BY m.sent_at DESC LIMIT 1) mail ON TRUE`

// DocumentRepo speichert Auftragsbestätigungen, Lieferscheine und Rückgabescheine.
type DocumentRepo struct{ db database.DBTX }

func scanDocument(row pgx.Row) (*domain.BusinessDocument, error) {
	d := &domain.BusinessDocument{}
	err := row.Scan(&d.ID, &d.TenantID, &d.Kind, &d.Number, &d.DocumentDate, &d.CustomerName, &d.QuoteID, &d.ProjectID, &d.PacklistID, &d.RequestID, &d.CreatedBy, &d.CreatedAt, &d.SentAt, &d.SentTo)
	return d, err
}

func (r *DocumentRepo) Create(ctx context.Context, d *domain.BusinessDocument) error {
	return translate(r.db.QueryRow(ctx, `INSERT INTO business_documents (id, tenant_id, kind, number, document_date, customer_name, quote_id, project_id, packlist_id, request_id, created_by, pdf)
		VALUES ($1,$2,$3,$4,$5::date,$6,$7,$8,$9,$10,$11,$12) RETURNING created_at`,
		d.ID, d.TenantID, d.Kind, d.Number, d.DocumentDate, d.CustomerName, d.QuoteID, d.ProjectID, d.PacklistID, d.RequestID, d.CreatedBy, d.PDF).Scan(&d.CreatedAt))
}

func (r *DocumentRepo) Get(ctx context.Context, id, tenantID uuid.UUID) (*domain.BusinessDocument, error) {
	d, err := scanDocument(r.db.QueryRow(ctx, documentSelect+` WHERE id=$1 AND tenant_id=$2`, id, tenantID))
	if err != nil {
		return nil, translate(err)
	}
	return d, translate(r.db.QueryRow(ctx, `SELECT pdf FROM business_documents WHERE id=$1 AND tenant_id=$2`, id, tenantID).Scan(&d.PDF))
}

func (r *DocumentRepo) AddMail(ctx context.Context, d *domain.BusinessDocument, to string, userID uuid.UUID) error {
	d.SentTo = to
	return translate(r.db.QueryRow(ctx, `INSERT INTO business_document_mails (tenant_id, document_id, sent_to, sent_by) VALUES ($1,$2,$3,$4) RETURNING sent_at`,
		d.TenantID, d.ID, to, userID).Scan(&d.SentAt))
}

func (r *DocumentRepo) ByRequest(ctx context.Context, tenantID, requestID uuid.UUID) (*domain.BusinessDocument, error) {
	return optional(scanDocument(r.db.QueryRow(ctx, documentSelect+` WHERE tenant_id=$1 AND request_id=$2`, tenantID, requestID)))
}

func (r *DocumentRepo) List(ctx context.Context, tenantID uuid.UUID, filter domain.DocumentFilter) ([]*domain.BusinessDocument, error) {
	rows, err := r.db.Query(ctx, documentSelect+` WHERE tenant_id=$1 AND ($2::uuid IS NULL OR quote_id=$2) AND ($3::uuid IS NULL OR project_id=$3)
		ORDER BY created_at DESC, id LIMIT 200`, tenantID, filter.QuoteID, filter.ProjectID)
	return collect(rows, err, scanDocument)
}
