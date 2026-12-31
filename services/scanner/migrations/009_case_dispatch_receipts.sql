ALTER TABLE scan_events ADD COLUMN case_reference JSONB;
ALTER TABLE scan_events ADD CONSTRAINT scan_case_reference_object CHECK(case_reference IS NULL OR jsonb_typeof(case_reference)='object');

CREATE TABLE scan_case_receipts (
 tenant_id UUID NOT NULL,
 operation_id UUID NOT NULL,
 actor_id UUID NOT NULL,
 dispatch_id UUID NOT NULL,
 receipt_sha256 TEXT NOT NULL CHECK(length(receipt_sha256)=64),
 receipt JSONB NOT NULL,
 events JSONB NOT NULL CHECK(jsonb_typeof(events)='array'),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,operation_id)
);
CREATE TABLE scan_case_events (
 tenant_id UUID NOT NULL,
 operation_id UUID NOT NULL,
 event_id UUID NOT NULL,
 PRIMARY KEY(tenant_id,event_id),
 FOREIGN KEY(tenant_id,operation_id) REFERENCES scan_case_receipts(tenant_id,operation_id),
 FOREIGN KEY(tenant_id,event_id) REFERENCES scan_events(tenant_id,id)
);
CREATE INDEX scan_case_events_group ON scan_case_events(tenant_id,operation_id);
CREATE FUNCTION protect_case_scan_event() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='DELETE' THEN
  IF OLD.case_reference IS NOT NULL THEN RAISE EXCEPTION 'case movement evidence is immutable'; END IF;
  RETURN OLD;
 END IF;
 IF OLD.case_reference IS NOT NULL OR NEW.case_reference IS NOT NULL THEN RAISE EXCEPTION 'case movement evidence is immutable'; END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER protect_case_scan_event BEFORE UPDATE OR DELETE ON scan_events FOR EACH ROW EXECUTE FUNCTION protect_case_scan_event();
CREATE TRIGGER scan_case_receipts_immutable BEFORE UPDATE OR DELETE ON scan_case_receipts FOR EACH ROW EXECUTE FUNCTION reject_return_photo_mutation();
CREATE TRIGGER scan_case_events_immutable BEFORE UPDATE OR DELETE ON scan_case_events FOR EACH ROW EXECUTE FUNCTION reject_return_photo_mutation();
