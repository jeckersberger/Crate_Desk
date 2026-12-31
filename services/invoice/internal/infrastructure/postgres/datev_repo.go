package postgres

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/jeckersberger/EquipFlow/pkg/common/database"
	"github.com/jeckersberger/EquipFlow/services/invoice/internal/domain"
)

const datevSettingsSelect = `SELECT s.tenant_id, s.consultant_number, s.client_number, s.fiscal_year_start_month, s.account_length,
	s.chart_of_accounts, s.next_account, s.updated_at,
	COALESCE((SELECT a.account_number FROM datev_accounts a WHERE a.tenant_id=s.tenant_id AND a.customer_id=$2), 0)
	FROM datev_settings s WHERE s.tenant_id=$1`

// DatevRepo implementiert domain.DatevRepository.
type DatevRepo struct{ db database.DBTX }

func (r *DatevRepo) GetSettings(ctx context.Context, tenantID uuid.UUID) (*domain.DatevSettings, error) {
	return r.settings(ctx, datevSettingsSelect, tenantID)
}

func (r *DatevRepo) GetSettingsForUpdate(ctx context.Context, tenantID uuid.UUID) (*domain.DatevSettings, error) {
	return r.settings(ctx, datevSettingsSelect+` FOR UPDATE OF s`, tenantID)
}

func (r *DatevRepo) settings(ctx context.Context, sql string, tenantID uuid.UUID) (*domain.DatevSettings, error) {
	s := &domain.DatevSettings{Configured: true}
	err := r.db.QueryRow(ctx, sql, tenantID, domain.CollectiveCustomer).Scan(&s.TenantID, &s.ConsultantNumber, &s.ClientNumber,
		&s.FiscalYearStartMonth, &s.AccountLength, &s.ChartOfAccounts, &s.NextAccount, &s.UpdatedAt, &s.CollectiveAccount)
	if err != nil {
		return nil, translate(err)
	}
	return s, nil
}

func (r *DatevRepo) SaveSettings(ctx context.Context, s *domain.DatevSettings) error {
	return translate(r.db.QueryRow(ctx, `INSERT INTO datev_settings
		(tenant_id, consultant_number, client_number, fiscal_year_start_month, account_length, chart_of_accounts, next_account)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (tenant_id) DO UPDATE SET consultant_number=EXCLUDED.consultant_number, client_number=EXCLUDED.client_number,
			fiscal_year_start_month=EXCLUDED.fiscal_year_start_month, account_length=EXCLUDED.account_length,
			chart_of_accounts=EXCLUDED.chart_of_accounts, next_account=EXCLUDED.next_account, updated_at=NOW()
		RETURNING updated_at`,
		s.TenantID, s.ConsultantNumber, s.ClientNumber, s.FiscalYearStartMonth, s.AccountLength, s.ChartOfAccounts, s.NextAccount).Scan(&s.UpdatedAt))
}

func (r *DatevRepo) ListAccounts(ctx context.Context, tenantID uuid.UUID) ([]*domain.DatevAccount, error) {
	rows, err := r.db.Query(ctx, `SELECT customer_id, account_number FROM datev_accounts WHERE tenant_id=$1`, tenantID)
	return collect(rows, err, func(row pgx.Row) (*domain.DatevAccount, error) {
		account := &domain.DatevAccount{}
		return account, row.Scan(&account.CustomerID, &account.AccountNumber)
	})
}

func (r *DatevRepo) SaveAccount(ctx context.Context, tenantID uuid.UUID, account domain.DatevAccount) error {
	return exec(ctx, r.db, `INSERT INTO datev_accounts (tenant_id, customer_id, account_number) VALUES ($1,$2,$3)
		ON CONFLICT (tenant_id, customer_id) DO UPDATE SET account_number=EXCLUDED.account_number, updated_at=NOW()`,
		tenantID, account.CustomerID, account.AccountNumber)
}

func (r *DatevRepo) RescaleAccounts(ctx context.Context, tenantID uuid.UUID, fromLength, toLength int) error {
	// Alte und neue Nummern haben verschieden viele Stellen und überschneiden sich nie.
	_, err := r.db.Exec(ctx, `UPDATE datev_accounts SET updated_at=NOW(), account_number =
		CASE WHEN $3::int >= $2::int THEN account_number * (10 ^ ($3::int - $2::int))::bigint ELSE account_number / (10 ^ ($2::int - $3::int))::bigint END
		WHERE tenant_id=$1`, tenantID, fromLength, toLength)
	return translate(err)
}

// ListDebtors nennt jeden Kunden mit Rechnung unter dem Namen seiner neuesten Rechnung.
func (r *DatevRepo) ListDebtors(ctx context.Context, tenantID uuid.UUID) ([]*domain.DatevDebtor, error) {
	rows, err := r.db.Query(ctx, `WITH customers AS (
			SELECT DISTINCT ON (customer_id) customer_id, customer_name FROM invoices
			WHERE tenant_id=$1 AND customer_id IS NOT NULL ORDER BY customer_id, created_at DESC, id
		), accounts AS (SELECT customer_id, account_number FROM datev_accounts WHERE tenant_id=$1)
		SELECT customer_id, COALESCE(customer_name, ''), account_number FROM customers FULL JOIN accounts USING (customer_id)
		WHERE customer_id <> $2 ORDER BY lower(COALESCE(customer_name, '')), customer_id`, tenantID, domain.CollectiveCustomer)
	return collect(rows, err, func(row pgx.Row) (*domain.DatevDebtor, error) {
		debtor := &domain.DatevDebtor{}
		return debtor, row.Scan(&debtor.CustomerID, &debtor.CustomerName, &debtor.AccountNumber)
	})
}
