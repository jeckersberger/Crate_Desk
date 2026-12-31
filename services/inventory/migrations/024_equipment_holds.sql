-- Rental holds from the workshop (failed electrical test, open repair). They are
-- entries of their own: the physical stock classes stay untouched, so returns
-- always work and a stock correction cannot remove a hold.
CREATE TABLE IF NOT EXISTS equipment_holds (
    tenant_id UUID NOT NULL,
    equipment_id UUID NOT NULL,
    reference_id UUID NOT NULL,
    source VARCHAR(20) NOT NULL CHECK (source IN ('echeck', 'repair')),
    quantity INTEGER NOT NULL CHECK (quantity > 0),
    reason TEXT NOT NULL DEFAULT '',
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_by UUID NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    released_by UUID,
    released_at TIMESTAMPTZ,
    PRIMARY KEY (tenant_id, equipment_id, reference_id),
    FOREIGN KEY (tenant_id, equipment_id) REFERENCES equipment(tenant_id, id) ON DELETE CASCADE,
    CHECK ((released_by IS NULL) = (released_at IS NULL))
);
CREATE INDEX IF NOT EXISTS equipment_holds_active ON equipment_holds(tenant_id, equipment_id) WHERE released_at IS NULL;
