ALTER TABLE flightcases ADD COLUMN revision BIGINT NOT NULL DEFAULT 1;

CREATE FUNCTION flightcase_revision() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 NEW.revision := OLD.revision + 1;
 RETURN NEW;
END;
$$;
CREATE TRIGGER flightcase_revision BEFORE UPDATE ON flightcases
FOR EACH ROW EXECUTE FUNCTION flightcase_revision();

-- Existing invalid rows are not silently rewritten. Every new membership must
-- be tenant-correct and bounded, including writes through the legacy API.
CREATE FUNCTION flightcase_membership_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE owner UUID; active BOOLEAN;
BEGIN
 IF TG_OP = 'DELETE' THEN
  UPDATE flightcases SET updated_at=NOW() WHERE id=OLD.flightcase_id;
  RETURN OLD;
 END IF;
 SELECT tenant_id,is_active INTO owner,active FROM flightcases WHERE id=NEW.flightcase_id FOR UPDATE;
 IF owner IS NULL OR NOT active THEN RAISE EXCEPTION 'Flightcase unavailable' USING ERRCODE='23514'; END IF;
 IF NOT EXISTS(SELECT 1 FROM equipment WHERE id=NEW.equipment_id AND tenant_id=owner) THEN
  RAISE EXCEPTION 'Equipment not in flightcase tenant' USING ERRCODE='23514';
 END IF;
 IF NEW.quantity IS NULL OR NEW.quantity < 1 OR NEW.quantity > 1000000 THEN
  RAISE EXCEPTION 'Invalid flightcase quantity' USING ERRCODE='23514';
 END IF;
 IF TG_OP='INSERT' AND (SELECT COUNT(*) FROM flightcase_items WHERE flightcase_id=NEW.flightcase_id)>=500 THEN
  RAISE EXCEPTION 'Flightcase item limit' USING ERRCODE='23514';
 END IF;
 UPDATE flightcases SET updated_at=NOW() WHERE id=NEW.flightcase_id;
 IF TG_OP='UPDATE' AND OLD.flightcase_id<>NEW.flightcase_id THEN
  UPDATE flightcases SET updated_at=NOW() WHERE id=OLD.flightcase_id;
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER flightcase_membership_guard BEFORE INSERT OR UPDATE OR DELETE ON flightcase_items
FOR EACH ROW EXECUTE FUNCTION flightcase_membership_guard();

CREATE TABLE flightcase_operations (
 tenant_id UUID NOT NULL, operation_id UUID NOT NULL,
 command_hash TEXT NOT NULL, result JSONB NOT NULL,
 PRIMARY KEY(tenant_id,operation_id)
);
CREATE TABLE flightcase_checks (
 id UUID PRIMARY KEY, tenant_id UUID NOT NULL, flightcase_id UUID NOT NULL,
 operation_id UUID NOT NULL, actor_id UUID NOT NULL,
 accepted_at TIMESTAMPTZ NOT NULL, result JSONB NOT NULL,
 UNIQUE(tenant_id,operation_id)
);
CREATE TABLE flightcase_resolutions (
 tenant_id UUID NOT NULL, operation_id UUID NOT NULL,
 command_hash TEXT NOT NULL, result JSONB NOT NULL,
 PRIMARY KEY(tenant_id,operation_id)
);
CREATE TRIGGER flightcase_resolutions_immutable BEFORE UPDATE OR DELETE ON flightcase_resolutions
FOR EACH ROW EXECUTE FUNCTION prevent_count_resolution_change();
CREATE INDEX flightcase_checks_scope ON flightcase_checks(tenant_id,flightcase_id,accepted_at DESC,id);
CREATE TRIGGER flightcase_operations_immutable BEFORE UPDATE OR DELETE ON flightcase_operations
FOR EACH ROW EXECUTE FUNCTION prevent_count_resolution_change();
CREATE TRIGGER flightcase_checks_immutable BEFORE UPDATE OR DELETE ON flightcase_checks
FOR EACH ROW EXECUTE FUNCTION prevent_count_resolution_change();
