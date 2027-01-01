-- The material of one project is read when it is opened, packed and handed out.
CREATE INDEX IF NOT EXISTS rental_allocations_project ON rental_allocations(tenant_id, project_id);
