-- Fahrzeuge: Werkstatt, Lademasse, Fuehrerscheinklasse, Kilometerstand und Prueftermine.
-- Volumen wird mit Nachkommastellen gefuehrt (Transporter haben z. B. 10,8 m3).
ALTER TABLE vehicles
    ALTER COLUMN volume_m3 TYPE NUMERIC(10,3),
    ADD COLUMN IF NOT EXISTS in_maintenance BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS loading_length_cm INTEGER,
    ADD COLUMN IF NOT EXISTS loading_width_cm INTEGER,
    ADD COLUMN IF NOT EXISTS loading_height_cm INTEGER,
    ADD COLUMN IF NOT EXISTS license_class VARCHAR(10),
    ADD COLUMN IF NOT EXISTS odometer_km INTEGER,
    ADD COLUMN IF NOT EXISTS hu_due_date DATE,
    ADD COLUMN IF NOT EXISTS uvv_due_date DATE,
    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

-- Nullwerte der alten, nicht abgesicherten Spalten bereinigen; capacity_kg war der
-- Vorgaenger von payload_kg und wird nur uebernommen, wenn payload_kg fehlt.
UPDATE vehicles SET
    payload_kg = COALESCE(NULLIF(payload_kg, 0), capacity_kg, 0),
    volume_m3 = COALESCE(volume_m3, 0),
    fuel_consumption = COALESCE(fuel_consumption, 0),
    is_active = COALESCE(is_active, TRUE),
    created_at = COALESCE(created_at, NOW()),
    type = CASE LOWER(COALESCE(type, 'van'))
        WHEN 'lkw' THEN 'truck'
        WHEN 'transporter' THEN 'van'
        WHEN 'pkw' THEN 'car'
        WHEN 'anhaenger' THEN 'trailer'
        ELSE COALESCE(type, 'van')
    END;

-- Touren: scheduled_at ist die geplante Abfahrt, arrival_at die geplante Ankunft.
ALTER TABLE transport_orders
    ADD COLUMN IF NOT EXISTS arrival_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS km_start INTEGER,
    ADD COLUMN IF NOT EXISTS km_end INTEGER,
    ADD CONSTRAINT transport_orders_period_check CHECK (arrival_at > scheduled_at),
    ADD CONSTRAINT transport_orders_km_check CHECK (km_start >= 0 AND km_end >= km_start);

UPDATE transport_orders SET
    status = COALESCE(status, 'planned'),
    type = COALESCE(type, 'delivery'),
    created_at = COALESCE(created_at, NOW()),
    updated_at = COALESCE(updated_at, NOW())
WHERE status IS NULL OR type IS NULL OR created_at IS NULL OR updated_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_transport_orders_vehicle ON transport_orders(tenant_id, vehicle_id, scheduled_at);

-- Ladung: Mandant direkt an der Position, Bezeichnung beim Verladen sowie Gewicht
-- und Volumen je Stueck. NULL bedeutet "nicht bekannt" und ist nicht dasselbe wie 0.
ALTER TABLE transport_items
    ADD COLUMN IF NOT EXISTS tenant_id UUID,
    ADD COLUMN IF NOT EXISTS equipment_name TEXT,
    ADD COLUMN IF NOT EXISTS weight_kg NUMERIC(10,3),
    ADD COLUMN IF NOT EXISTS volume_m3 NUMERIC(10,3);

UPDATE transport_items i SET
    tenant_id = o.tenant_id,
    quantity = GREATEST(COALESCE(i.quantity, 1), 1)
FROM transport_orders o WHERE o.id = i.order_id;

ALTER TABLE transport_items ALTER COLUMN tenant_id SET NOT NULL;
CREATE INDEX IF NOT EXISTS idx_transport_items_tenant ON transport_items(tenant_id, order_id);

-- Fahrtprotokoll: Statuswechsel, Kilometerkorrekturen und Notizen einer Tour.
CREATE TABLE IF NOT EXISTS transport_order_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    order_id UUID NOT NULL REFERENCES transport_orders(id) ON DELETE CASCADE,
    kind VARCHAR(20) NOT NULL CHECK (kind IN ('created', 'status', 'mileage', 'note')),
    from_status VARCHAR(50),
    to_status VARCHAR(50),
    note TEXT,
    actor_id UUID NOT NULL,
    actor_email TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);
CREATE INDEX IF NOT EXISTS idx_transport_order_events_order ON transport_order_events(tenant_id, order_id, created_at);
