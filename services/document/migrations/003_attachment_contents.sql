-- Real attachment files. The bytes live next to the metadata so they are part
-- of every PostgreSQL cluster backup. Rows created before this migration only
-- carry a file_path text; they have no content row and cannot be downloaded.
ALTER TABLE attachments ALTER COLUMN file_path SET DEFAULT '';
CREATE UNIQUE INDEX attachments_tenant_id_identity ON attachments(tenant_id, id);

CREATE TABLE attachment_contents (
    attachment_id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    content BYTEA NOT NULL CHECK (octet_length(content) BETWEEN 1 AND 10485760),
    sha256 CHAR(64) NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, attachment_id) REFERENCES attachments(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX attachment_contents_tenant ON attachment_contents(tenant_id, attachment_id);
