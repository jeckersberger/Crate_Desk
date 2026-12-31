-- Several buildings: main warehouses and external ones with a contact person.
ALTER TABLE warehouses ADD COLUMN IF NOT EXISTS kind VARCHAR(20) NOT NULL DEFAULT 'main';
ALTER TABLE warehouses ADD COLUMN IF NOT EXISTS contact_name VARCHAR(255);
ALTER TABLE warehouses ADD COLUMN IF NOT EXISTS contact_phone VARCHAR(100);
ALTER TABLE warehouses ADD COLUMN IF NOT EXISTS contact_email VARCHAR(255);

ALTER TABLE warehouses DROP CONSTRAINT IF EXISTS warehouses_kind_check;
ALTER TABLE warehouses ADD CONSTRAINT warehouses_kind_check CHECK (kind IN ('main', 'external'));

-- A small external warehouse needs no zones: a place may hang directly below a building.
ALTER TABLE stock_locations ADD COLUMN IF NOT EXISTS warehouse_id UUID REFERENCES warehouses(id);

UPDATE stock_locations l
SET zone_id = r.zone_id
FROM racks r
WHERE r.id = l.rack_id AND r.tenant_id = l.tenant_id AND l.zone_id IS NULL;

UPDATE stock_locations l
SET warehouse_id = z.warehouse_id
FROM zones z
WHERE z.id = l.zone_id AND z.tenant_id = l.tenant_id AND l.warehouse_id IS NULL;

CREATE INDEX IF NOT EXISTS idx_stock_locations_warehouse ON stock_locations(tenant_id, warehouse_id);
