ALTER TABLE equipment ADD COLUMN rfid_revision BIGINT NOT NULL DEFAULT 0 CHECK (rfid_revision >= 0);

-- Fail before indexing if existing rows collide under the new canonical key.
-- Existing business data is intentionally left untouched.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM equipment
        WHERE rfid_tag IS NOT NULL AND btrim(rfid_tag) <> ''
        GROUP BY tenant_id, upper(btrim(rfid_tag))
        HAVING count(*) > 1
    ) THEN
        RAISE EXCEPTION 'Existing canonical RFID duplicates must be resolved before migration 012';
    END IF;
END;
$$;

CREATE UNIQUE INDEX equipment_tenant_rfid_canonical_unique
    ON equipment (tenant_id, upper(btrim(rfid_tag)))
    WHERE rfid_tag IS NOT NULL AND btrim(rfid_tag) <> '';

CREATE FUNCTION advance_equipment_rfid_revision() RETURNS TRIGGER AS $$
BEGIN
    IF NEW.rfid_tag IS DISTINCT FROM OLD.rfid_tag THEN
        NEW.rfid_revision := OLD.rfid_revision + 1;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_equipment_rfid_revision BEFORE UPDATE ON equipment
    FOR EACH ROW EXECUTE FUNCTION advance_equipment_rfid_revision();
