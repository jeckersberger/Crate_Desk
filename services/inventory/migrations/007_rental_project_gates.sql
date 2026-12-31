CREATE TABLE rental_project_gates (
    tenant_id UUID NOT NULL,
    project_id UUID NOT NULL,
    state TEXT NOT NULL DEFAULT 'open' CHECK (state IN ('open', 'closed')),
    version BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, project_id)
);

ALTER TABLE rental_operations ADD COLUMN lifecycle_version BIGINT;
