-- What a category asks for at issue and return: meter readings of single devices
-- and cleaning before the next issue. The defaults keep every category unchanged.
ALTER TABLE categories
    ADD COLUMN IF NOT EXISTS reading_kinds TEXT[] NOT NULL DEFAULT '{}'
        CHECK (reading_kinds <@ ARRAY['hours', 'km', 'fuel', 'count']),
    ADD COLUMN IF NOT EXISTS clean_after_return BOOLEAN NOT NULL DEFAULT FALSE;

-- Readings are never overwritten: a correction supersedes the earlier entry.
CREATE TABLE IF NOT EXISTS equipment_readings (
    id UUID NOT NULL,
    tenant_id UUID NOT NULL,
    equipment_id UUID NOT NULL,
    kind VARCHAR(10) NOT NULL CHECK (kind IN ('hours', 'km', 'fuel', 'count')),
    value NUMERIC(12, 1) NOT NULL CHECK (value >= 0 AND (kind <> 'fuel' OR value <= 100)),
    moment VARCHAR(10) NOT NULL CHECK (moment IN ('checkout', 'checkin', 'manual')),
    project_id UUID,
    note TEXT NOT NULL DEFAULT '',
    recorded_by UUID NOT NULL,
    recorded_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    superseded_at TIMESTAMPTZ,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, equipment_id) REFERENCES equipment(tenant_id, id) ON DELETE CASCADE,
    CHECK ((moment = 'manual') = (project_id IS NULL))
);
CREATE INDEX IF NOT EXISTS equipment_readings_latest ON equipment_readings(tenant_id, equipment_id, kind, recorded_at DESC) WHERE superseded_at IS NULL;
CREATE UNIQUE INDEX IF NOT EXISTS equipment_readings_project ON equipment_readings(tenant_id, project_id, equipment_id, moment, kind) WHERE superseded_at IS NULL AND project_id IS NOT NULL;

-- Returned material that has to be cleaned before it is handed out again. It
-- stays in stock and can be planned; only the issue waits.
CREATE TABLE IF NOT EXISTS equipment_cleaning (
    tenant_id UUID NOT NULL,
    id UUID NOT NULL,
    equipment_id UUID NOT NULL,
    project_id UUID,
    quantity INTEGER NOT NULL CHECK (quantity > 0),
    cleaned INTEGER NOT NULL DEFAULT 0,
    returned_at TIMESTAMPTZ NOT NULL,
    updated_by UUID,
    updated_at TIMESTAMPTZ,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, equipment_id) REFERENCES equipment(tenant_id, id) ON DELETE CASCADE,
    CHECK (cleaned BETWEEN 0 AND quantity)
);
CREATE INDEX IF NOT EXISTS equipment_cleaning_open ON equipment_cleaning(tenant_id, equipment_id) WHERE cleaned < quantity;
