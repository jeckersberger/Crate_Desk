-- Prevent double-booking of equipment for overlapping periods within a tenant.
-- Uses a trigger-based approach instead of exclusion constraint to avoid
-- PostgreSQL 16+ IMMUTABLE requirement for index expressions with tstzrange().

CREATE OR REPLACE FUNCTION check_equipment_overlap()
RETURNS TRIGGER AS $$
BEGIN
    IF NEW.allocated_from IS NOT NULL AND NEW.allocated_until IS NOT NULL THEN
        IF EXISTS (
            SELECT 1 FROM project_equipment
            WHERE equipment_id = NEW.equipment_id
              AND id != COALESCE(NEW.id, '00000000-0000-0000-0000-000000000000'::uuid)
              AND allocated_from IS NOT NULL
              AND allocated_until IS NOT NULL
              AND allocated_from < NEW.allocated_until
              AND allocated_until > NEW.allocated_from
        ) THEN
            RAISE EXCEPTION 'Equipment % is already allocated for an overlapping period',
                NEW.equipment_id
                USING ERRCODE = 'exclusion_violation';
        END IF;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;

DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM pg_trigger WHERE tgname = 'trg_check_equipment_overlap'
    ) THEN
        CREATE TRIGGER trg_check_equipment_overlap
            BEFORE INSERT OR UPDATE ON project_equipment
            FOR EACH ROW
            EXECUTE FUNCTION check_equipment_overlap();
    END IF;
END $$;
