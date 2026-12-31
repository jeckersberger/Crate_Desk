-- Partnerfirmen sind normale Adressdaten; eine technische Verbindung zwischen
-- zwei CrateDesk-Installationen gibt es nicht. "pending" (wartet auf Verbindung)
-- hat deshalb keine Bedeutung mehr.
ALTER TABLE federation_partners
    ADD COLUMN contact_name VARCHAR(255) NOT NULL DEFAULT '',
    ADD COLUMN email VARCHAR(254) NOT NULL DEFAULT '',
    ADD COLUMN phone VARCHAR(100) NOT NULL DEFAULT '',
    ADD COLUMN address TEXT NOT NULL DEFAULT '';

UPDATE federation_partners SET status = 'active'
WHERE status IS NULL OR status NOT IN ('active', 'inactive', 'blocked');
ALTER TABLE federation_partners
    ALTER COLUMN status SET DEFAULT 'active',
    ALTER COLUMN status SET NOT NULL,
    ADD CONSTRAINT federation_partners_status_check CHECK (status IN ('active', 'inactive', 'blocked'));

-- Zumietung: was, wie viel, fuer welches Projekt, zu welchem Preis.
-- total_cost NULL bedeutet "Preis noch offen"; 0 ist eine kostenlose Leihe.
ALTER TABLE federation_requests
    ADD COLUMN item_description VARCHAR(500) NOT NULL DEFAULT '',
    ADD COLUMN quantity INTEGER NOT NULL DEFAULT 1 CHECK (quantity BETWEEN 1 AND 1000000),
    ADD COLUMN project_id UUID,
    ADD COLUMN project_name VARCHAR(255) NOT NULL DEFAULT '',
    ADD COLUMN revision INTEGER NOT NULL DEFAULT 1,
    ALTER COLUMN total_cost TYPE BIGINT,
    ALTER COLUMN total_cost DROP DEFAULT;

UPDATE federation_requests SET status = 'pending'
WHERE status IS NULL OR status NOT IN ('pending', 'approved', 'received', 'returned', 'rejected', 'canceled');
ALTER TABLE federation_requests
    ALTER COLUMN status SET NOT NULL,
    ADD CONSTRAINT federation_requests_status_check
        CHECK (status IN ('pending', 'approved', 'received', 'returned', 'rejected', 'canceled'));

CREATE TABLE federation_request_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    request_id UUID NOT NULL REFERENCES federation_requests(id) ON DELETE CASCADE,
    from_status VARCHAR(50) NOT NULL DEFAULT '',
    to_status VARCHAR(50) NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    actor_id UUID NOT NULL,
    actor_name VARCHAR(255) NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_federation_requests_project ON federation_requests(tenant_id, project_id);
CREATE INDEX idx_federation_request_events_request ON federation_request_events(tenant_id, request_id, created_at);
