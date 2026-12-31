ALTER TABLE scan_sessions ADD COLUMN finalized_at TIMESTAMPTZ;
ALTER TABLE scan_sessions ADD COLUMN protocol_sha256 TEXT;
ALTER TABLE scan_sessions ADD COLUMN protocol_command_hash TEXT;
ALTER TABLE scan_sessions ADD COLUMN protocol_snapshot JSONB;
CREATE UNIQUE INDEX scan_sessions_tenant_identity ON scan_sessions(tenant_id,id);
CREATE TABLE scan_session_events (
 tenant_id UUID NOT NULL,session_id UUID NOT NULL,event_id UUID NOT NULL,
 PRIMARY KEY(tenant_id,event_id),
 FOREIGN KEY(tenant_id,session_id) REFERENCES scan_sessions(tenant_id,id),
 FOREIGN KEY(tenant_id,event_id) REFERENCES scan_events(tenant_id,id)
);
CREATE INDEX scan_session_events_session ON scan_session_events(tenant_id,session_id,event_id);
CREATE INDEX scan_sessions_project_history ON scan_sessions(tenant_id,project_id,started_at DESC,id DESC);
CREATE FUNCTION protect_session_protocol() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
 IF OLD.finalized_at IS NOT NULL AND NEW IS DISTINCT FROM OLD THEN RAISE EXCEPTION 'finalized protocol is immutable'; END IF;
 IF COALESCE(OLD.signature_data,'')<>'' AND NEW.signature_data IS DISTINCT FROM OLD.signature_data THEN RAISE EXCEPTION 'accepted signature is immutable'; END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER protect_session_protocol BEFORE UPDATE ON scan_sessions FOR EACH ROW EXECUTE FUNCTION protect_session_protocol();
