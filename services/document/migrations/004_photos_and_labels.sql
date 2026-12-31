-- Photos of equipment and equipment types. Only re-encoded JPEG versions are
-- stored, never the uploaded file, so no camera metadata can leave the system.
-- The photo with the lowest position is the title picture.
CREATE TABLE photos (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    reference_type VARCHAR(20) NOT NULL CHECK (reference_type IN ('equipment', 'equipment_type')),
    reference_id UUID NOT NULL,
    position INTEGER NOT NULL CHECK (position >= 0),
    shop_visible BOOLEAN NOT NULL DEFAULT FALSE,
    width INTEGER NOT NULL CHECK (width > 0),
    height INTEGER NOT NULL CHECK (height > 0),
    large BYTEA NOT NULL CHECK (octet_length(large) BETWEEN 1 AND 10485760),
    thumbnail BYTEA NOT NULL CHECK (octet_length(thumbnail) BETWEEN 1 AND 1048576),
    uploaded_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT photos_position UNIQUE (tenant_id, reference_type, reference_id, position) DEFERRABLE INITIALLY DEFERRED
);

-- What a file is about ("Anleitung", "Prüfprotokoll 2026"), independent of its name.
ALTER TABLE attachments ADD COLUMN label VARCHAR(120) NOT NULL DEFAULT '';
