-- Scanner history reflects the quantities and disposition accepted by rental core.
-- Legacy rows intentionally keep zero/empty: their logs did not prove movement.
ALTER TABLE scan_events ADD COLUMN IF NOT EXISTS quantity INTEGER NOT NULL DEFAULT 0 CHECK (quantity >= 0);
ALTER TABLE scan_events ADD COLUMN IF NOT EXISTS disposition VARCHAR(20) NOT NULL DEFAULT '' CHECK (disposition IN ('', 'serviceable', 'damaged'));
