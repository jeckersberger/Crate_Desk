ALTER TABLE scan_events
    ADD COLUMN source_unassigned BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN from_location_id UUID,
    ADD COLUMN to_location_id UUID,
    ADD COLUMN stock_revision BIGINT NOT NULL DEFAULT 0 CHECK (stock_revision >= 0);
