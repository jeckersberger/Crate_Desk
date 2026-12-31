ALTER TABLE equipment ADD COLUMN quantity_blocked INTEGER NOT NULL DEFAULT 0 CHECK (quantity_blocked >= 0);

CREATE TABLE rental_allocations (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    project_id UUID NOT NULL,
    equipment_id UUID NOT NULL REFERENCES equipment(id),
    quantity INTEGER NOT NULL CHECK (quantity >= 0),
    checked_out INTEGER NOT NULL DEFAULT 0 CHECK (checked_out >= 0),
    returned INTEGER NOT NULL DEFAULT 0 CHECK (returned >= 0),
    returned_damaged INTEGER NOT NULL DEFAULT 0 CHECK (returned_damaged >= 0),
    starts_at TIMESTAMPTZ,
    ends_at TIMESTAMPTZ,
    status TEXT NOT NULL DEFAULT 'allocated',
    notes TEXT NOT NULL DEFAULT '',
    UNIQUE (tenant_id, project_id, equipment_id),
    CHECK (checked_out <= quantity),
    CHECK (returned + returned_damaged <= checked_out),
    CHECK (starts_at IS NULL OR ends_at IS NULL OR ends_at > starts_at)
);
CREATE INDEX rental_allocations_equipment ON rental_allocations(tenant_id, equipment_id);
CREATE TABLE rental_operations (
    tenant_id UUID NOT NULL,
    operation_id UUID NOT NULL,
    command_hash TEXT NOT NULL,
    result JSONB NOT NULL,
    PRIMARY KEY (tenant_id, operation_id)
);
CREATE TABLE rental_outbox (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    operation_id UUID NOT NULL,
    event_type TEXT NOT NULL,
    payload JSONB NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    published_at TIMESTAMPTZ,
    UNIQUE (tenant_id, operation_id)
);
