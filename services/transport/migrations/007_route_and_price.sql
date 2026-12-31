-- Kilometerpreis je Fahrzeug sowie Strecke und Preis einer Tour für den Kunden.
-- Der Preis wird an der Tour festgehalten: ein neuer Fahrzeugpreis ändert alte Touren nicht.
ALTER TABLE vehicles
    ADD COLUMN IF NOT EXISTS km_rate_cents INTEGER
        CONSTRAINT vehicles_km_rate_check CHECK (km_rate_cents BETWEEN 0 AND 100000);

ALTER TABLE transport_orders
    ADD COLUMN IF NOT EXISTS distance_km NUMERIC(6,1)
        CONSTRAINT transport_orders_distance_check CHECK (distance_km BETWEEN 0 AND 20000),
    ADD COLUMN IF NOT EXISTS round_trip BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS route_minutes INTEGER
        CONSTRAINT transport_orders_route_minutes_check CHECK (route_minutes BETWEEN 0 AND 100000),
    ADD COLUMN IF NOT EXISTS km_rate_cents INTEGER
        CONSTRAINT transport_orders_km_rate_check CHECK (km_rate_cents BETWEEN 0 AND 100000),
    ADD COLUMN IF NOT EXISTS billable BOOLEAN NOT NULL DEFAULT TRUE;

-- Zugang zum Routendienst je Firma, verschlüsselt gespeichert.
CREATE TABLE IF NOT EXISTS route_access (
    tenant_id UUID PRIMARY KEY,
    sealed_key BYTEA NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
