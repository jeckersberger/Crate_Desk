CREATE TABLE rental_packing_items (
    tenant_id UUID NOT NULL,
    id UUID NOT NULL,
    packlist_id UUID NOT NULL,
    project_id UUID NOT NULL,
    equipment_id UUID NOT NULL REFERENCES equipment(id),
    allocation_id UUID NOT NULL REFERENCES rental_allocations(id),
    quantity_packed INTEGER NOT NULL CHECK (quantity_packed >= 0),
    revision BIGINT NOT NULL CHECK (revision > 0),
    status TEXT NOT NULL CHECK (status IN ('active','removed')),
    snapshot_allocation JSONB NOT NULL,
    PRIMARY KEY (tenant_id,id)
);
CREATE UNIQUE INDEX rental_packing_active_allocation ON rental_packing_items(tenant_id,allocation_id) WHERE status='active';
CREATE INDEX rental_packing_project ON rental_packing_items(tenant_id,project_id);
CREATE INDEX rental_packing_packlist ON rental_packing_items(tenant_id,packlist_id);
