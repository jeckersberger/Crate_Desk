CREATE TABLE case_policies (tenant_id UUID NOT NULL,case_id UUID NOT NULL,revision BIGINT NOT NULL DEFAULT 0,result JSONB NOT NULL,PRIMARY KEY(tenant_id,case_id));
CREATE TABLE case_dispatches (tenant_id UUID NOT NULL,id UUID NOT NULL,case_id UUID NOT NULL,project_id UUID NOT NULL,status TEXT NOT NULL,revision BIGINT NOT NULL,result JSONB NOT NULL,PRIMARY KEY(tenant_id,id));
CREATE UNIQUE INDEX case_dispatch_exclusive ON case_dispatches(tenant_id,case_id) WHERE status IN ('draft','prepared','checked_out');
CREATE INDEX case_dispatch_project ON case_dispatches(tenant_id,project_id,id);
CREATE TABLE case_dispatch_lines (tenant_id UUID NOT NULL,dispatch_id UUID NOT NULL,equipment_id UUID NOT NULL,allocation_id UUID NOT NULL,from_location_id UUID,prepared BIGINT NOT NULL DEFAULT 0 CHECK(prepared>=0),outstanding BIGINT NOT NULL DEFAULT 0 CHECK(outstanding>=0),PRIMARY KEY(tenant_id,dispatch_id,equipment_id),FOREIGN KEY(tenant_id,dispatch_id) REFERENCES case_dispatches(tenant_id,id));
CREATE INDEX case_dispatch_allocation ON case_dispatch_lines(tenant_id,allocation_id);
CREATE TABLE case_dispatch_operations (tenant_id UUID NOT NULL,operation_id UUID NOT NULL,target_id UUID,command_hash TEXT NOT NULL,result JSONB,resolution JSONB,accepted_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),PRIMARY KEY(tenant_id,operation_id),CHECK(result IS NOT NULL OR resolution IS NOT NULL));
CREATE TRIGGER case_dispatch_operation_immutable BEFORE UPDATE OR DELETE ON case_dispatch_operations FOR EACH ROW EXECUTE FUNCTION prevent_count_resolution_change();
CREATE FUNCTION guard_case_dispatch_operation_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 PERFORM pg_advisory_xact_lock(hashtextextended(NEW.tenant_id::text||':'||NEW.operation_id::text,0));
 IF EXISTS(SELECT 1 FROM case_dispatch_operations WHERE tenant_id=NEW.tenant_id AND operation_id=NEW.operation_id) THEN
  RAISE EXCEPTION 'operation_id belongs to a case dispatch' USING ERRCODE='23505',CONSTRAINT='case_dispatch_operation_identity';
 END IF;
 RETURN NEW;
END; $$;
CREATE TRIGGER rental_case_identity BEFORE INSERT ON rental_operations FOR EACH ROW EXECUTE FUNCTION guard_case_dispatch_operation_identity();
CREATE TRIGGER count_case_identity BEFORE INSERT ON stock_count_resolutions FOR EACH ROW EXECUTE FUNCTION guard_case_dispatch_operation_identity();
CREATE TRIGGER flightcase_case_identity BEFORE INSERT ON flightcase_operations FOR EACH ROW EXECUTE FUNCTION guard_case_dispatch_operation_identity();
CREATE TRIGGER flightcase_resolution_case_identity BEFORE INSERT ON flightcase_resolutions FOR EACH ROW EXECUTE FUNCTION guard_case_dispatch_operation_identity();
CREATE TRIGGER warehouse_case_identity BEFORE INSERT ON warehouse_operation_claims FOR EACH ROW EXECUTE FUNCTION guard_case_dispatch_operation_identity();

CREATE FUNCTION guard_case_allocation_balances() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE p BIGINT; o BIGINT;
BEGIN
 SELECT COALESCE(SUM(prepared),0),COALESCE(SUM(outstanding),0) INTO p,o FROM case_dispatch_lines WHERE tenant_id=NEW.tenant_id AND allocation_id=NEW.id;
 IF NEW.quantity-NEW.checked_out<p OR NEW.checked_out-NEW.returned-NEW.returned_damaged<o OR (NEW.status='released' AND p+o>0) THEN
  RAISE EXCEPTION 'allocation quantities belong to a case dispatch' USING ERRCODE='23514',CONSTRAINT='case_allocation_balances';
 END IF;
 RETURN NEW;
END; $$;
CREATE TRIGGER rental_case_balances BEFORE INSERT OR UPDATE ON rental_allocations FOR EACH ROW EXECUTE FUNCTION guard_case_allocation_balances();
CREATE FUNCTION guard_case_project_close() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.state='closed' AND EXISTS(SELECT 1 FROM case_dispatches WHERE tenant_id=NEW.tenant_id AND project_id=NEW.project_id AND status IN ('draft','prepared','checked_out')) THEN
  RAISE EXCEPTION 'project has an unfinished case dispatch' USING ERRCODE='23514',CONSTRAINT='case_project_close';
 END IF;
 RETURN NEW;
END; $$;
CREATE TRIGGER rental_case_close BEFORE INSERT OR UPDATE ON rental_project_gates FOR EACH ROW EXECUTE FUNCTION guard_case_project_close();
CREATE FUNCTION guard_case_packing_overlap() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.status='active' AND EXISTS(SELECT 1 FROM case_dispatch_lines WHERE tenant_id=NEW.tenant_id AND allocation_id=NEW.allocation_id AND (prepared>0 OR outstanding>0)) THEN
  RAISE EXCEPTION 'allocation belongs to a case dispatch' USING ERRCODE='23514',CONSTRAINT='case_packing_overlap';
 END IF;
 RETURN NEW;
END; $$;
CREATE TRIGGER rental_case_packing BEFORE INSERT OR UPDATE ON rental_packing_items FOR EACH ROW EXECUTE FUNCTION guard_case_packing_overlap();
