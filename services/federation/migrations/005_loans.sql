-- Leihe zwischen zwei verbundenen Firmen. Jede Seite führt ihre eigenen Zeilen;
-- was der Partner meldet, ändert nur den Eintrag zur eigenen Anfrage.

-- Schalter "Geräte für Partner freigeben". Ohne Zeile: aus.
CREATE TABLE federation_lending_settings (
    tenant_id UUID PRIMARY KEY,
    enabled BOOLEAN NOT NULL,
    updated_by UUID NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Was Partner sehen dürfen. partner_id NULL gilt für alle. Ausnahmen gewinnen immer.
-- ref_id gehört dem Inventardienst, label ist nur der zuletzt gesehene Name.
CREATE TABLE federation_shares (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    partner_id UUID REFERENCES federation_partners(id),
    kind VARCHAR(20) NOT NULL CHECK (kind IN ('category', 'type', 'device', 'set')),
    ref_id UUID NOT NULL,
    label VARCHAR(255) NOT NULL DEFAULT '',
    excluded BOOLEAN NOT NULL DEFAULT FALSE,
    day_price BIGINT CHECK (day_price BETWEEN 0 AND 1000000000), -- Cent netto je Stück und Tag
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CHECK (day_price IS NULL OR (NOT excluded AND kind <> 'category')),
    UNIQUE NULLS NOT DISTINCT (tenant_id, partner_id, kind, ref_id)
);

-- Bedingungen je Partner. customer_id: der eine Kunde, auf den Angebote und Projekte laufen.
CREATE TABLE federation_lending_terms (
    partner_id UUID PRIMARY KEY REFERENCES federation_partners(id),
    tenant_id UUID NOT NULL,
    discount_bp INTEGER NOT NULL DEFAULT 0 CHECK (discount_bp BETWEEN 0 AND 10000), -- 1000 = 10 %
    price_on_request BOOLEAN NOT NULL DEFAULT FALSE,
    customer_id UUID,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Eine Leihe, beim Verleiher (lender) und beim Leihenden (borrower) je eine Zeile mit
-- derselben id. terms: vereinbart, vor der Zusage angefragt. wish: offener Wunsch des
-- Leihenden. proposal: offener Gegenvorschlag des Verleihers.
CREATE TABLE federation_loans (
    tenant_id UUID NOT NULL,
    id UUID NOT NULL,
    role VARCHAR(10) NOT NULL CHECK (role IN ('lender', 'borrower')),
    partner_id UUID NOT NULL REFERENCES federation_partners(id),
    status VARCHAR(20) NOT NULL CHECK (status IN ('requested', 'confirmed', 'out', 'returning', 'closed', 'declined', 'withdrawn')),
    starts_at TIMESTAMPTZ NOT NULL,
    ends_at TIMESTAMPTZ NOT NULL,
    terms JSONB NOT NULL,
    wish JSONB,
    proposal JSONB,
    asked JSONB NOT NULL DEFAULT '[]',          -- was der Leihende je angefragt hat; nur dem kann der Partner zustimmen
    devices JSONB NOT NULL DEFAULT '[]',
    notes JSONB NOT NULL DEFAULT '[]',          -- Hinweise für die eigenen Leute
    message TEXT NOT NULL DEFAULT '',           -- letzter Text des Leihenden
    answer TEXT NOT NULL DEFAULT '',            -- letzter Text des Verleihers
    project_id UUID,
    project_name VARCHAR(255) NOT NULL DEFAULT '',
    quote_id UUID,
    attempt INTEGER NOT NULL DEFAULT 1,         -- zählt die Versuche einer Zusage
    revision INTEGER NOT NULL DEFAULT 1,        -- gegen gleichzeitiges Bearbeiten
    request_version INTEGER NOT NULL DEFAULT 0, -- letzte Nachricht des Leihenden
    state_version INTEGER NOT NULL DEFAULT 0,   -- letzte Nachricht des Verleihers
    pending VARCHAR(20) NOT NULL DEFAULT '',    -- Aktion des Leihenden, die der Partner noch nicht bestätigt hat
    outgoing JSON,                              -- letzte eigene Nachricht, für eine neue Verbindung
    message_id UUID,                            -- solange sie nicht zugestellt ist
    brought_back_at TIMESTAMPTZ,
    closed_at TIMESTAMPTZ,
    due_at TIMESTAMPTZ,                         -- nächster Abgleich mit dem eigenen Lager
    created_by UUID,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, id),
    CHECK (ends_at > starts_at),
    CHECK (role = 'lender' OR project_id IS NOT NULL)
);
CREATE INDEX idx_federation_loans_partner ON federation_loans(partner_id, status);
CREATE INDEX idx_federation_loans_project ON federation_loans(tenant_id, project_id);
CREATE INDEX idx_federation_loans_due ON federation_loans(due_at) WHERE due_at IS NOT NULL;
CREATE INDEX idx_federation_loans_message ON federation_loans(message_id) WHERE message_id IS NOT NULL;

-- Verlauf. notice ist der Titel eines Hinweises, solange er noch zu verschicken ist.
CREATE TABLE federation_loan_events (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    loan_id UUID NOT NULL,
    seq BIGINT GENERATED ALWAYS AS IDENTITY,
    actor_name VARCHAR(255) NOT NULL DEFAULT '', -- leer: vom Partner oder automatisch
    text TEXT NOT NULL,
    note TEXT NOT NULL DEFAULT '',
    notice VARCHAR(255),
    notice_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    FOREIGN KEY (tenant_id, loan_id) REFERENCES federation_loans(tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX idx_federation_loan_events_loan ON federation_loan_events(tenant_id, loan_id, seq);
CREATE INDEX idx_federation_loan_events_notice ON federation_loan_events(notice_at) WHERE notice IS NOT NULL;

-- Die früheren Angebote waren nie erreichbar. Aktive werden zu Freigaben für alle; sichtbar
-- wird davon erst etwas, wenn die Firma das Freigeben einschaltet.
INSERT INTO federation_shares (tenant_id, kind, ref_id, day_price)
SELECT tenant_id, 'device', equipment_id, MAX(CASE WHEN daily_rate BETWEEN 1 AND 1000000000 THEN daily_rate END)
FROM shared_listings WHERE COALESCE(is_active, FALSE) GROUP BY tenant_id, equipment_id;
ALTER TABLE federation_requests DROP COLUMN listing_id;
DROP TABLE shared_listings;
