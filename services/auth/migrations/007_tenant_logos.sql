-- Firmenlogo je Mandant. Gespeichert wird nur das vom Dienst neu erzeugte Bild,
-- nie die hochgeladene Datei. tenants.logo_url bleibt unverändert bestehen.
CREATE TABLE IF NOT EXISTS tenant_logos (
    tenant_id UUID PRIMARY KEY REFERENCES tenants(id) ON DELETE CASCADE,
    content_type TEXT NOT NULL CHECK (content_type IN ('image/png', 'image/jpeg')),
    image BYTEA NOT NULL CHECK (octet_length(image) BETWEEN 1 AND 4194304),
    width INTEGER NOT NULL CHECK (width > 0),
    height INTEGER NOT NULL CHECK (height > 0),
    version TEXT NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
