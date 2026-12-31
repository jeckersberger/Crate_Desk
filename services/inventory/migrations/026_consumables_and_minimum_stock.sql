-- Consumables (tape, batteries, fog fluid) leave the stock for good when they are
-- issued. Devices keep their behaviour: they are issued and come back.
ALTER TABLE equipment
    ADD COLUMN kind VARCHAR(20) NOT NULL DEFAULT 'device' CHECK (kind IN ('device', 'consumable')),
    ADD COLUMN unit VARCHAR(20) NOT NULL DEFAULT 'Stück' CHECK (btrim(unit) <> ''),
    ADD COLUMN minimum_stock INTEGER NOT NULL DEFAULT 0 CHECK (minimum_stock >= 0);
CREATE INDEX equipment_minimum_stock ON equipment(tenant_id) WHERE minimum_stock > 0 AND is_active;

-- Issued consumables are settled at once: they count as returned, so nothing is
-- outstanding, and "consumed" says how much of that never came back.
ALTER TABLE rental_allocations
    ADD COLUMN consumed INTEGER NOT NULL DEFAULT 0 CHECK (consumed >= 0 AND consumed <= returned);

-- Copy of the warehouse service's places, refreshed whenever the stock list is
-- read. It carries names and the building a place belongs to, never quantities.
CREATE TABLE stock_places (
    tenant_id UUID NOT NULL,
    location_id UUID NOT NULL,
    code VARCHAR(100) NOT NULL,
    warehouse_id UUID,
    warehouse_name VARCHAR(255) NOT NULL DEFAULT '',
    is_active BOOLEAN NOT NULL DEFAULT TRUE,
    PRIMARY KEY (tenant_id, location_id)
);
CREATE INDEX stock_places_warehouse ON stock_places(tenant_id, warehouse_id);

-- Optional additional minimum for one building.
CREATE TABLE equipment_warehouse_minimums (
    tenant_id UUID NOT NULL,
    equipment_id UUID NOT NULL,
    warehouse_id UUID NOT NULL,
    minimum_stock INTEGER NOT NULL CHECK (minimum_stock > 0),
    PRIMARY KEY (tenant_id, equipment_id, warehouse_id),
    FOREIGN KEY (tenant_id, equipment_id) REFERENCES equipment(tenant_id, id) ON DELETE CASCADE
);

-- One row per undershoot. It stays open until the stock has recovered, so that a
-- shortage is announced once and not with every booking.
CREATE TABLE low_stock_alerts (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    equipment_id UUID NOT NULL,
    warehouse_id UUID,
    quantity INTEGER NOT NULL,
    minimum_stock INTEGER NOT NULL,
    opened_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    closed_at TIMESTAMPTZ,
    notified_at TIMESTAMPTZ,
    attempts INTEGER NOT NULL DEFAULT 0,
    next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, equipment_id) REFERENCES equipment(tenant_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX low_stock_alerts_open ON low_stock_alerts
    (tenant_id, equipment_id, COALESCE(warehouse_id, '00000000-0000-0000-0000-000000000000'::uuid)) WHERE closed_at IS NULL;
CREATE INDEX low_stock_alerts_due ON low_stock_alerts(next_attempt_at) WHERE notified_at IS NULL AND closed_at IS NULL;

-- The only definition of "minimum undershot": list, counters and notifications read it.
CREATE VIEW low_stock AS
SELECT e.tenant_id, e.id AS equipment_id, NULL::uuid AS warehouse_id,
       COALESCE(e.quantity_available, 0)::integer AS quantity, e.minimum_stock
  FROM equipment e
 WHERE e.is_active AND e.minimum_stock > 0 AND COALESCE(e.quantity_available, 0) < e.minimum_stock
UNION ALL
SELECT m.tenant_id, m.equipment_id, m.warehouse_id, COALESCE(stored.quantity, 0)::integer, m.minimum_stock
  FROM equipment_warehouse_minimums m
  JOIN equipment e ON e.tenant_id = m.tenant_id AND e.id = m.equipment_id AND e.is_active
  LEFT JOIN LATERAL (
        SELECT SUM(l.quantity_available) AS quantity
          FROM equipment_location_stock l
          JOIN stock_places p ON p.tenant_id = l.tenant_id AND p.location_id = l.location_id
         WHERE l.tenant_id = m.tenant_id AND l.equipment_id = m.equipment_id AND p.warehouse_id = m.warehouse_id
       ) stored ON TRUE
 WHERE COALESCE(stored.quantity, 0) < m.minimum_stock;
