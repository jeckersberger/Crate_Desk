-- Antworten von Kunden, die der Firma noch gemeldet werden müssen, haben hier NULL.
-- Der Hinweis hängt damit an der Antwort selbst und geht bei keiner Störung verloren.
ALTER TABLE quotes ADD COLUMN response_notified_at TIMESTAMPTZ;
UPDATE quotes SET response_notified_at = NOW() WHERE customer_response IS NOT NULL;
CREATE INDEX idx_quotes_response_notice ON quotes (customer_response_at)
    WHERE customer_response IS NOT NULL AND response_notified_at IS NULL;

-- Belege selbst sind unveränderlich, deshalb steht der Versand per E-Mail daneben.
CREATE TABLE business_document_mails (
    id          UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   UUID NOT NULL,
    document_id UUID NOT NULL REFERENCES business_documents(id),
    sent_to     TEXT NOT NULL,
    sent_by     UUID NOT NULL,
    sent_at     TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_business_document_mails ON business_document_mails (tenant_id, document_id, sent_at DESC);
