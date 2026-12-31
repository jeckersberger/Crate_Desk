DROP INDEX IF EXISTS rental_allocations_manual;
CREATE UNIQUE INDEX rental_allocations_manual
    ON rental_allocations(tenant_id,project_id,equipment_id)
    WHERE requirement_id IS NULL AND status NOT IN ('returned','released');
