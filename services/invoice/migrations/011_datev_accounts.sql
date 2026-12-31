-- Invoice Service: Migration 011
-- DATEV: Berater- und Mandantennummer je Firma sowie eine dauerhafte
-- Debitorennummer je Kunde statt eines aus dem Namen berechneten Kontos.

CREATE TABLE datev_settings (
    tenant_id               UUID PRIMARY KEY,
    consultant_number       BIGINT   NOT NULL CHECK (consultant_number BETWEEN 1001 AND 9999999),
    client_number           BIGINT   NOT NULL CHECK (client_number BETWEEN 1 AND 99999),
    fiscal_year_start_month SMALLINT NOT NULL DEFAULT 1 CHECK (fiscal_year_start_month BETWEEN 1 AND 12),
    account_length          SMALLINT NOT NULL DEFAULT 4 CHECK (account_length BETWEEN 4 AND 8),
    chart_of_accounts       TEXT     NOT NULL DEFAULT 'skr03' CHECK (chart_of_accounts IN ('skr03', 'skr04')),
    -- Nächste automatisch zu vergebende Nummer. Sie läuft nur vorwärts, damit
    -- eine frei gewordene Nummer nicht an einen anderen Kunden geht.
    next_account            BIGINT   NOT NULL,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- customer_id 00000000-0000-0000-0000-000000000000 ist das Sammelkonto für
-- Rechnungen ohne Kundenbezug. So verhindert eine einzige Regel, dass zwei
-- Kunden oder ein Kunde und das Sammelkonto dieselbe Nummer tragen.
CREATE TABLE datev_accounts (
    tenant_id      UUID   NOT NULL REFERENCES datev_settings(tenant_id) ON DELETE CASCADE,
    customer_id    UUID   NOT NULL,
    account_number BIGINT NOT NULL CHECK (account_number BETWEEN 10000 AND 699999999),
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, customer_id),
    CONSTRAINT datev_accounts_number_unique UNIQUE (tenant_id, account_number)
);

CREATE INDEX IF NOT EXISTS idx_invoices_customer ON invoices(tenant_id, customer_id) WHERE customer_id IS NOT NULL;
