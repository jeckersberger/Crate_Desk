-- Entries of version 2 carry a checksum over all their fields and the previous checksum.
-- Older rows were never written by a service and stay outside the check.
ALTER TABLE audit_logs ADD COLUMN IF NOT EXISTS hash_version SMALLINT;

CREATE INDEX IF NOT EXISTS idx_audit_logs_tenant_sequence ON audit_logs(tenant_id, sequence_number DESC);

-- The log can only grow.
CREATE OR REPLACE FUNCTION audit_logs_append_only() RETURNS trigger AS $$
BEGIN
    RAISE EXCEPTION 'audit_logs is append-only';
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS audit_logs_append_only ON audit_logs;
CREATE TRIGGER audit_logs_append_only BEFORE UPDATE OR DELETE ON audit_logs
    FOR EACH ROW EXECUTE FUNCTION audit_logs_append_only();
