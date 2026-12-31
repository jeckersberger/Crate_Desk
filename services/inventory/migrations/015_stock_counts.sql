CREATE TABLE stock_counts (
 tenant_id UUID NOT NULL,
 id UUID NOT NULL,
 header JSONB NOT NULL,
 completion JSONB,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 PRIMARY KEY(tenant_id,id)
);
CREATE TABLE stock_count_equipment (
 tenant_id UUID NOT NULL,
 count_id UUID NOT NULL,
 equipment_id UUID NOT NULL,
 baseline JSONB NOT NULL,
 PRIMARY KEY(tenant_id,count_id,equipment_id),
 FOREIGN KEY(tenant_id,count_id) REFERENCES stock_counts(tenant_id,id),
 FOREIGN KEY(tenant_id,equipment_id) REFERENCES equipment(tenant_id,id)
);
CREATE TABLE stock_count_lines (
 tenant_id UUID NOT NULL,
 count_id UUID NOT NULL,
 equipment_id UUID NOT NULL,
 location_id UUID,
 line JSONB NOT NULL,
 UNIQUE NULLS NOT DISTINCT(tenant_id,count_id,equipment_id,location_id),
 FOREIGN KEY(tenant_id,count_id,equipment_id) REFERENCES stock_count_equipment(tenant_id,count_id,equipment_id)
);
CREATE TABLE stock_count_audit (
 tenant_id UUID NOT NULL,
 count_id UUID NOT NULL,
 operation_id UUID NOT NULL,
 actor_id UUID NOT NULL,
 action TEXT NOT NULL,
 payload JSONB NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 PRIMARY KEY(tenant_id,operation_id),
 FOREIGN KEY(tenant_id,count_id) REFERENCES stock_counts(tenant_id,id)
);
CREATE INDEX stock_counts_recent ON stock_counts(tenant_id,created_at DESC,id DESC);
CREATE INDEX equipment_history_count ON equipment_history(tenant_id,equipment_id,created_at DESC,id DESC)
 WHERE action='stock.count_completed';
