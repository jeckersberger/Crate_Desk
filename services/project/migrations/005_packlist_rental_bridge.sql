ALTER TABLE packlists ADD COLUMN revision BIGINT NOT NULL DEFAULT 1;
ALTER TABLE packlist_items ADD COLUMN allocation_id UUID;
ALTER TABLE packlist_items ADD COLUMN packing_revision BIGINT NOT NULL DEFAULT 0;
ALTER TABLE packlist_items ADD COLUMN rental_projection JSONB;
CREATE TABLE packlist_operations (
 tenant_id UUID NOT NULL,
 operation_id UUID NOT NULL,
 project_id UUID NOT NULL,
 request_hash TEXT NOT NULL,
 operation JSONB NOT NULL,
 result JSONB,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id,operation_id)
);
