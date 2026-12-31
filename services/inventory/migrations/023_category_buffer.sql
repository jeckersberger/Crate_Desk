-- Preparation/turnaround time per category. The default keeps every existing
-- category, booking and availability result unchanged.
ALTER TABLE categories ADD COLUMN IF NOT EXISTS buffer_hours INTEGER NOT NULL DEFAULT 0
    CHECK (buffer_hours BETWEEN 0 AND 2160);

-- Material that physically returned but is not rentable before available_from.
-- The buffer in force at the return is frozen, so later category changes do not
-- rewrite accepted returns.
CREATE TABLE IF NOT EXISTS rental_turnarounds (
    tenant_id UUID NOT NULL,
    operation_id UUID NOT NULL,
    allocation_id UUID NOT NULL REFERENCES rental_allocations(id) ON DELETE CASCADE,
    equipment_id UUID NOT NULL,
    quantity INTEGER NOT NULL CHECK (quantity > 0),
    damaged BOOLEAN NOT NULL DEFAULT FALSE,
    returned_at TIMESTAMPTZ NOT NULL,
    available_from TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, operation_id, allocation_id),
    FOREIGN KEY (tenant_id, equipment_id) REFERENCES equipment(tenant_id, id) ON DELETE CASCADE,
    CHECK (available_from > returned_at)
);
CREATE INDEX IF NOT EXISTS rental_turnarounds_equipment ON rental_turnarounds(tenant_id, equipment_id, available_from);
