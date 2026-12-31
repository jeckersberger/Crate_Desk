ALTER TABLE documents
    ADD COLUMN IF NOT EXISTS document_number VARCHAR(100) NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_documents_tenant_number
    ON documents(tenant_id, document_number)
    WHERE document_number <> '';
