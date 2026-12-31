-- Verleihsperren: hold_active merkt sich eine im Inventar gesetzte und noch nicht aufgehobene Sperre.
-- Vorhandene Reparaturen und E-Checks bleiben ohne Sperre, bis sie jemand in der Werkstatt setzt.
ALTER TABLE maintenance_tasks
    ADD COLUMN hold_active BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN hold_quantity INTEGER NOT NULL DEFAULT 0,
    ADD CONSTRAINT maintenance_tasks_hold_check CHECK (NOT hold_active OR hold_quantity > 0);
ALTER TABLE echeck_records
    ADD COLUMN hold_active BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN hold_quantity INTEGER NOT NULL DEFAULT 0,
    ADD CONSTRAINT echeck_records_hold_check CHECK (NOT hold_active OR hold_quantity > 0);
