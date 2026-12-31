CREATE TABLE rental_packing_gates (
    tenant_id UUID NOT NULL,
    packlist_id UUID NOT NULL,
    project_id UUID NOT NULL,
    state TEXT NOT NULL DEFAULT 'open' CHECK (state IN ('open','closed')),
    version BIGINT NOT NULL DEFAULT 0,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id,packlist_id)
);
CREATE INDEX rental_packing_gates_project ON rental_packing_gates(tenant_id,project_id);
