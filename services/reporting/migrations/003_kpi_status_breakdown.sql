-- Verteilung von Geräten und Projekten je Status zum Zeitpunkt der Berechnung.
ALTER TABLE kpi_snapshots
    ADD COLUMN IF NOT EXISTS equipment_status JSONB NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS project_status JSONB NOT NULL DEFAULT '{}',
    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();
