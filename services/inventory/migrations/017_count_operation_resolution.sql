CREATE TABLE stock_count_resolutions (
 tenant_id UUID NOT NULL,
 operation_id UUID NOT NULL,
 command_hash TEXT NOT NULL,
 outcome TEXT NOT NULL CHECK (outcome IN ('accepted','cancelled')),
 result JSONB NOT NULL,
 PRIMARY KEY (tenant_id,operation_id)
);
CREATE FUNCTION prevent_count_resolution_change() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 RAISE EXCEPTION 'Count operation resolutions are immutable';
END;
$$;
CREATE TRIGGER stock_count_resolution_immutable BEFORE UPDATE OR DELETE ON stock_count_resolutions
FOR EACH ROW EXECUTE FUNCTION prevent_count_resolution_change();
