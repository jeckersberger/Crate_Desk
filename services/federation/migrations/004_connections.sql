-- Verbindung zwischen zwei CrateDesk-Installationen. Partnerfirmen ohne Eintrag in
-- federation_connections bleiben reine Adressdaten.

-- Eigene Identität je Firma. Der private Schlüssel ist mit FEDERATION_ENCRYPTION_KEY
-- verschlüsselt. address: NULL = PUBLIC_APP_URL, '' = nicht von außen erreichbar.
CREATE TABLE federation_identities (
    tenant_id UUID PRIMARY KEY,
    instance_id UUID NOT NULL UNIQUE,
    public_key BYTEA NOT NULL CHECK (octet_length(public_key) = 32),
    private_key_sealed BYTEA NOT NULL,
    display_name VARCHAR(255) NOT NULL DEFAULT '',
    address VARCHAR(500),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Vom Geheimnis der Einladung steht hier nur der daraus abgeleitete Prüfschlüssel.
-- Mit ihm lässt sich die Einladung prüfen, aber nicht einlösen.
CREATE TABLE federation_invitations (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id UUID NOT NULL,
    partner_id UUID REFERENCES federation_partners(id),
    verify_key BYTEA NOT NULL UNIQUE CHECK (octet_length(verify_key) = 32),
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    revoked_at TIMESTAMPTZ,
    used_at TIMESTAMPTZ,
    used_public_key BYTEA,
    connection_id UUID
);
CREATE INDEX idx_federation_invitations_tenant ON federation_invitations(tenant_id, created_at);

-- Höchstens eine Verbindung je Partnerfirma. Nach dem Trennen bleibt die Zeile als
-- Verlauf stehen, der Schlüssel der Gegenseite ist dann verworfen.
CREATE TABLE federation_connections (
    partner_id UUID PRIMARY KEY REFERENCES federation_partners(id),
    tenant_id UUID NOT NULL,
    connection_id UUID NOT NULL,
    peer_instance_id UUID NOT NULL,
    peer_public_key BYTEA,
    peer_name VARCHAR(255) NOT NULL DEFAULT '',
    peer_address VARCHAR(500) NOT NULL DEFAULT '',
    check_code VARCHAR(40) NOT NULL,
    connected_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    disconnected_at TIMESTAMPTZ,
    disconnected_by VARCHAR(10) NOT NULL DEFAULT '' CHECK (disconnected_by IN ('', 'us', 'partner')),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(), -- letztes Lebenszeichen in beide Richtungen
    reached_at TIMESTAMPTZ,                          -- zuletzt selbst dort angekommen
    unreachable_since TIMESTAMPTZ,
    last_error TEXT NOT NULL DEFAULT '',
    failures INTEGER NOT NULL DEFAULT 0,
    retry_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    send_until TIMESTAMPTZ,
    poll_until TIMESTAMPTZ,
    CHECK ((disconnected_at IS NULL) = (peer_public_key IS NOT NULL))
);
CREATE UNIQUE INDEX idx_federation_connections_peer
    ON federation_connections(tenant_id, peer_instance_id) WHERE disconnected_at IS NULL;

-- Ausgehende Nachrichten, je Partner in der Reihenfolge von seq.
CREATE TABLE federation_outbox (
    seq BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    id UUID NOT NULL UNIQUE,
    tenant_id UUID NOT NULL,
    partner_id UUID NOT NULL REFERENCES federation_partners(id),
    connection_id UUID NOT NULL,
    kind VARCHAR(100) NOT NULL,
    payload JSON NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    finished_at TIMESTAMPTZ,
    outcome VARCHAR(20) NOT NULL DEFAULT '' CHECK (outcome IN ('', 'delivered', 'rejected', 'discarded')),
    note TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_federation_outbox_open ON federation_outbox(partner_id, seq) WHERE finished_at IS NULL;
CREATE INDEX idx_federation_outbox_finished ON federation_outbox(finished_at) WHERE finished_at IS NOT NULL;

-- Jede empfangene Nachricht wirkt genau einmal. Die Zeilen sind klein und bleiben:
-- so ist auch eine sehr späte Wiederholung wirkungslos.
CREATE TABLE federation_inbox (
    partner_id UUID NOT NULL REFERENCES federation_partners(id),
    message_id UUID NOT NULL,
    tenant_id UUID NOT NULL,
    kind VARCHAR(100) NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    rejected BOOLEAN NOT NULL DEFAULT FALSE,
    note TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (partner_id, message_id)
);

-- Sofortige Fragen an Partner, die ihre Nachrichten selbst abholen.
CREATE TABLE federation_questions (
    id UUID PRIMARY KEY,
    tenant_id UUID NOT NULL,
    partner_id UUID NOT NULL REFERENCES federation_partners(id),
    connection_id UUID NOT NULL,
    kind VARCHAR(100) NOT NULL,
    payload JSON NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    taken_at TIMESTAMPTZ,
    answer JSON
);
CREATE INDEX idx_federation_questions_partner ON federation_questions(partner_id, created_at);

-- Bereits verwendete Einmalwerte signierter Anfragen; werden nach Minuten gelöscht.
CREATE TABLE federation_nonces (
    signer BYTEA NOT NULL,
    nonce VARCHAR(64) NOT NULL,
    seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (signer, nonce)
);
CREATE INDEX idx_federation_nonces_seen ON federation_nonces(seen_at);

-- Getrennte Partner, die es noch erfahren müssen. Der Schlüssel dient nur noch dieser
-- einen Mitteilung und verschwindet danach, spätestens mit expires_at.
CREATE TABLE federation_farewells (
    tenant_id UUID NOT NULL,
    peer_instance_id UUID NOT NULL,
    connection_id UUID NOT NULL,
    peer_public_key BYTEA NOT NULL,
    peer_address VARCHAR(500) NOT NULL,
    failures INTEGER NOT NULL DEFAULT 0,
    retry_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    expires_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (tenant_id, peer_instance_id)
);
