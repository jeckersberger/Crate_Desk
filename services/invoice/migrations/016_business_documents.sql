-- Auftragsbestätigungen, Lieferscheine und Rückgabescheine. Das fertige PDF wird
-- aufbewahrt; es ändert sich nicht, wenn Angebot, Projekt oder Gestaltung sich ändern.
CREATE TABLE IF NOT EXISTS business_documents (
    id             UUID PRIMARY KEY,
    tenant_id      UUID NOT NULL,
    kind           TEXT NOT NULL CHECK (kind IN ('order_confirmation', 'delivery_note', 'return_note')),
    number         TEXT NOT NULL,
    document_date  DATE NOT NULL,
    customer_name  TEXT NOT NULL,
    quote_id       UUID,
    project_id     UUID,
    packlist_id    UUID,
    request_id     UUID NOT NULL,
    created_by     UUID NOT NULL,
    pdf            BYTEA NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, number),
    UNIQUE (tenant_id, request_id),
    CHECK (quote_id IS NOT NULL OR project_id IS NOT NULL)
);
CREATE INDEX IF NOT EXISTS idx_business_documents_project ON business_documents (tenant_id, project_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_business_documents_quote ON business_documents (tenant_id, quote_id, created_at DESC);

CREATE TRIGGER trg_business_documents_immutable BEFORE UPDATE OR DELETE ON business_documents
    FOR EACH ROW EXECUTE FUNCTION protect_archived_document();
