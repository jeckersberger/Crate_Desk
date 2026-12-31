-- Kaution: eine Sicherheit, kein Umsatz. Sie steht deshalb neben den Rechnungen und erscheint
-- weder im Umsatz noch in der Umsatzsteuer. Erst eine Verrechnung mit einer Rechnung ist eine Zahlung.
ALTER TABLE quotes ADD COLUMN deposit BIGINT NOT NULL DEFAULT 0 CHECK (deposit >= 0);

CREATE TABLE deposits (
    id               UUID PRIMARY KEY,
    tenant_id        UUID NOT NULL,
    project_id       UUID NOT NULL,
    project_name     TEXT NOT NULL,
    customer_id      UUID,
    customer_name    TEXT NOT NULL,
    customer_address TEXT NOT NULL DEFAULT '',
    language         TEXT NOT NULL DEFAULT 'de',
    amount           BIGINT NOT NULL CHECK (amount > 0),
    note             TEXT NOT NULL DEFAULT '',
    created_by       UUID NOT NULL,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, project_id)
);
CREATE INDEX idx_deposits_customer ON deposits (tenant_id, customer_id);

-- Bewegungen sind wie Zahlungen festgeschrieben (GoBD); eine Korrektur ist eine Gegenbuchung.
CREATE TABLE deposit_movements (
    id                   UUID PRIMARY KEY,
    tenant_id            UUID NOT NULL,
    deposit_id           UUID NOT NULL REFERENCES deposits(id),
    kind                 TEXT NOT NULL CHECK (kind IN ('received', 'returned', 'retained', 'offset')),
    amount               BIGINT NOT NULL,
    movement_date        DATE NOT NULL,
    method               TEXT NOT NULL DEFAULT '',
    reason               TEXT NOT NULL DEFAULT '',
    invoice_id           UUID REFERENCES invoices(id),
    payment_id           UUID UNIQUE REFERENCES payments(id),
    reverses_movement_id UUID UNIQUE REFERENCES deposit_movements(id),
    created_by           UUID NOT NULL,
    created_at           TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp(),
    CHECK ((reverses_movement_id IS NULL AND amount > 0) OR (reverses_movement_id IS NOT NULL AND amount < 0)),
    CHECK ((kind = 'offset') = (invoice_id IS NOT NULL AND payment_id IS NOT NULL))
);
CREATE INDEX idx_deposit_movements_deposit ON deposit_movements (deposit_id, created_at);
CREATE INDEX idx_deposit_movements_date ON deposit_movements (tenant_id, movement_date) WHERE kind = 'retained';

CREATE FUNCTION protect_deposit_movement() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'deposit movement % is immutable', OLD.id USING ERRCODE = 'restrict_violation';
END;
$$;
CREATE TRIGGER trg_deposit_movements_immutable BEFORE UPDATE OR DELETE ON deposit_movements
    FOR EACH ROW EXECUTE FUNCTION protect_deposit_movement();

-- Quittung zu einer Bewegung. Das fertige PDF wird aufbewahrt.
CREATE TABLE deposit_receipts (
    movement_id UUID PRIMARY KEY REFERENCES deposit_movements(id),
    tenant_id   UUID NOT NULL,
    number      TEXT NOT NULL,
    pdf         BYTEA NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (tenant_id, number)
);
CREATE FUNCTION protect_deposit_receipt() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'deposit receipt % is immutable', OLD.number USING ERRCODE = 'restrict_violation';
END;
$$;
CREATE TRIGGER trg_deposit_receipts_immutable BEFORE UPDATE OR DELETE ON deposit_receipts
    FOR EACH ROW EXECUTE FUNCTION protect_deposit_receipt();
