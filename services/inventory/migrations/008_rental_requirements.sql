CREATE TABLE rental_requirements (
    tenant_id UUID NOT NULL,
    id UUID NOT NULL,
    project_id UUID NOT NULL,
    equipment_id UUID NOT NULL REFERENCES equipment(id),
    kind TEXT NOT NULL CHECK (kind IN ('reservation','packlist')),
    quantity INTEGER NOT NULL CHECK (quantity > 0),
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('pending','confirmed','cancelled')),
    revision BIGINT NOT NULL CHECK (revision > 0),
    allocation_id UUID REFERENCES rental_allocations(id),
    PRIMARY KEY (tenant_id,id),
    CHECK (ends_at > starts_at)
);
CREATE INDEX rental_requirements_project ON rental_requirements(tenant_id,project_id);
CREATE INDEX rental_requirements_equipment ON rental_requirements(tenant_id,equipment_id);

ALTER TABLE rental_allocations ADD COLUMN requirement_id UUID;
ALTER TABLE rental_allocations ADD COLUMN source_kind TEXT NOT NULL DEFAULT 'manual';
ALTER TABLE rental_allocations DROP CONSTRAINT rental_allocations_tenant_id_project_id_equipment_id_key;
CREATE UNIQUE INDEX rental_allocations_manual ON rental_allocations(tenant_id,project_id,equipment_id) WHERE requirement_id IS NULL;
CREATE UNIQUE INDEX rental_allocations_requirement ON rental_allocations(tenant_id,requirement_id) WHERE requirement_id IS NOT NULL;
ALTER TABLE rental_allocations ADD FOREIGN KEY (tenant_id,requirement_id) REFERENCES rental_requirements(tenant_id,id) DEFERRABLE INITIALLY DEFERRED;
