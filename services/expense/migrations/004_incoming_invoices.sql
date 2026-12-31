-- Eingehende E-Rechnungen (XRechnung, ZUGFeRD, Factur-X). Die Originaldatei bleibt
-- unverändert gespeichert; document ist ihr gelesener Inhalt für die Anzeige.
CREATE TABLE IF NOT EXISTS incoming_invoices (
    id             UUID PRIMARY KEY,
    tenant_id      UUID NOT NULL,
    file_name      VARCHAR(200) NOT NULL,
    mime_type      VARCHAR(50) NOT NULL CHECK (mime_type IN ('application/pdf', 'application/xml')),
    content        BYTEA NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 10485760),
    sha256         CHAR(64) NOT NULL,
    document       JSONB NOT NULL,
    invoice_number TEXT NOT NULL,
    seller_name    TEXT NOT NULL,
    issue_date     DATE NOT NULL,
    due_date       DATE,
    gross          BIGINT NOT NULL,
    currency       CHAR(3) NOT NULL,
    type_code      VARCHAR(10) NOT NULL,
    created_by     UUID,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, sha256)
);
CREATE INDEX IF NOT EXISTS idx_incoming_invoices_tenant ON incoming_invoices(tenant_id, created_at DESC);

-- Eine E-Rechnung mit mehreren Steuersätzen ergibt mehrere Ausgaben.
ALTER TABLE expenses ADD COLUMN IF NOT EXISTS incoming_invoice_id UUID REFERENCES incoming_invoices(id) ON DELETE SET NULL;
CREATE INDEX IF NOT EXISTS idx_expenses_incoming ON expenses(incoming_invoice_id) WHERE incoming_invoice_id IS NOT NULL;
