CREATE UNIQUE INDEX scan_events_tenant_id_identity ON scan_events(tenant_id,id);
CREATE TABLE return_photos (
 id UUID PRIMARY KEY,
 tenant_id UUID NOT NULL,
 event_id UUID NOT NULL,
 equipment_id UUID NOT NULL,
 project_id UUID NOT NULL,
 metadata JSONB NOT NULL,
 original_bytes BYTEA NOT NULL CHECK(octet_length(original_bytes) BETWEEN 1 AND 3145728),
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 FOREIGN KEY(tenant_id,event_id) REFERENCES scan_events(tenant_id,id)
);
CREATE INDEX return_photos_event ON return_photos(tenant_id,event_id,created_at,id);
CREATE INDEX return_photos_equipment ON return_photos(tenant_id,equipment_id,created_at DESC,id DESC);
CREATE INDEX return_photos_project ON return_photos(tenant_id,project_id,created_at DESC,id DESC);
CREATE FUNCTION reject_return_photo_mutation() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'return photo evidence is immutable'; END;
$$;
CREATE TRIGGER return_photos_immutable BEFORE UPDATE OR DELETE ON return_photos FOR EACH ROW EXECUTE FUNCTION reject_return_photo_mutation();
