CREATE TABLE warehouse_operation_claims (
 tenant_id UUID NOT NULL,operation_id UUID NOT NULL,command_hash TEXT NOT NULL,
 PRIMARY KEY(tenant_id,operation_id)
);
CREATE TABLE warehouse_receipts (
 tenant_id UUID NOT NULL,operation_id UUID NOT NULL,equipment_id UUID NOT NULL,
 actor_id UUID NOT NULL,accepted_at TIMESTAMPTZ NOT NULL,result JSONB NOT NULL,
 PRIMARY KEY(tenant_id,operation_id),
 FOREIGN KEY(tenant_id,operation_id) REFERENCES warehouse_operation_claims(tenant_id,operation_id)
);
CREATE INDEX warehouse_receipts_history ON warehouse_receipts(tenant_id,equipment_id,accepted_at DESC,operation_id);
CREATE TABLE warehouse_resolutions (
 tenant_id UUID NOT NULL,operation_id UUID NOT NULL,command_hash TEXT NOT NULL,
 result JSONB NOT NULL,PRIMARY KEY(tenant_id,operation_id),
 FOREIGN KEY(tenant_id,operation_id) REFERENCES warehouse_operation_claims(tenant_id,operation_id)
);
CREATE TRIGGER warehouse_claims_immutable BEFORE UPDATE OR DELETE ON warehouse_operation_claims FOR EACH ROW EXECUTE FUNCTION prevent_count_resolution_change();
CREATE TRIGGER warehouse_receipts_immutable BEFORE UPDATE OR DELETE ON warehouse_receipts FOR EACH ROW EXECUTE FUNCTION prevent_count_resolution_change();
CREATE TRIGGER warehouse_resolutions_immutable BEFORE UPDATE OR DELETE ON warehouse_resolutions FOR EACH ROW EXECUTE FUNCTION prevent_count_resolution_change();

-- Older command families must never commit a command reusing a warehouse
-- acceptance or cancellation UUID. Their entire transaction rolls back.
CREATE FUNCTION guard_warehouse_operation_identity() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE hash TEXT;
BEGIN
 PERFORM pg_advisory_xact_lock(hashtextextended(NEW.tenant_id::text||':'||NEW.operation_id::text,0));
 SELECT command_hash INTO hash FROM warehouse_operation_claims WHERE tenant_id=NEW.tenant_id AND operation_id=NEW.operation_id;
 IF hash IS NOT NULL THEN
  IF TG_TABLE_NAME <> 'rental_operations' OR hash <> NEW.command_hash OR
     EXISTS(SELECT 1 FROM warehouse_resolutions WHERE tenant_id=NEW.tenant_id AND operation_id=NEW.operation_id AND result->>'outcome'='cancelled') THEN
   RAISE EXCEPTION 'operation_id belongs to warehouse booking or cancellation' USING ERRCODE='23505',CONSTRAINT='warehouse_operation_identity';
  END IF;
 END IF;
 RETURN NEW;
END;
$$;
CREATE TRIGGER rental_warehouse_identity BEFORE INSERT ON rental_operations FOR EACH ROW EXECUTE FUNCTION guard_warehouse_operation_identity();
CREATE TRIGGER count_resolution_warehouse_identity BEFORE INSERT ON stock_count_resolutions FOR EACH ROW EXECUTE FUNCTION guard_warehouse_operation_identity();
CREATE TRIGGER flightcase_warehouse_identity BEFORE INSERT ON flightcase_operations FOR EACH ROW EXECUTE FUNCTION guard_warehouse_operation_identity();
CREATE TRIGGER flightcase_resolution_warehouse_identity BEFORE INSERT ON flightcase_resolutions FOR EACH ROW EXECUTE FUNCTION guard_warehouse_operation_identity();
