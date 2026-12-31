package postgres

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	apperrors "github.com/jeckersberger/EquipFlow/pkg/common/errors"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

// Store implementiert domain.Store auf einem PostgreSQL-Pool.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore erzeugt den Store.
func NewStore(pool *pgxpool.Pool) *Store { return &Store{pool: pool} }

// Repos liefert Repositories ohne Transaktion.
func (s *Store) Repos() domain.Repositories { return repositories(s.pool) }

// InTx führt fn in einer Transaktion aus.
func (s *Store) InTx(ctx context.Context, fn func(domain.Repositories) error) error {
	return database.WithTx(ctx, s.pool, func(tx pgx.Tx) error { return fn(repositories(tx)) })
}

func repositories(db database.DBTX) domain.Repositories {
	return domain.Repositories{
		Invoices: &InvoiceRepo{db}, Items: &ItemRepo{db}, Sequences: &SequenceRepo{db}, Payments: &PaymentRepo{db},
		Quotes: &QuoteRepo{db}, QuoteItems: &QuoteItemRepo{db}, Dunning: &DunningRepo{db}, Bank: &BankRepo{db}, Datev: &DatevRepo{db},
		Reports: &ReportRepo{db},
		Layouts: &LayoutRepo{db}, Documents: &DocumentRepo{db}, Deposits: &DepositRepo{db},
	}
}

// translate macht aus bekannten Datenbankfehlern fachliche Antworten.
func translate(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return apperrors.ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505":
			return apperrors.Wrap(apperrors.ErrConflict, "Der Eintrag ist bereits vorhanden.")
		case "23001":
			return apperrors.Wrap(apperrors.ErrConflict, "Abgeschlossene Rechnungen und Buchungen sind unveränderlich.")
		case "23503":
			return apperrors.Wrap(apperrors.ErrConflict, "Der Eintrag wird noch an anderer Stelle verwendet.")
		}
	}
	return err
}

func exec(ctx context.Context, db database.DBTX, sql string, args ...any) error {
	tag, err := db.Exec(ctx, sql, args...)
	if err != nil {
		return translate(err)
	}
	if tag.RowsAffected() == 0 {
		return apperrors.ErrNotFound
	}
	return nil
}

func collect[T any](rows pgx.Rows, err error, scan func(pgx.Row) (*T, error)) ([]*T, error) {
	if err != nil {
		return nil, translate(err)
	}
	defer rows.Close()
	result := []*T{}
	for rows.Next() {
		value, err := scan(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, value)
	}
	return result, rows.Err()
}

func pageBounds(page, perPage int) (limit, offset int) {
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 20
	}
	return perPage, (page - 1) * perPage
}

func nilIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
