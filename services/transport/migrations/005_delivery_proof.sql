-- Liefernachweis: Die bisher ungenutzte Tabelle delivery_proofs bekommt die Unterschrift
-- als PNG in der Datenbank (Teil der Sicherung), genau einen Nachweis je Tour und Schutz
-- vor nachtraeglichen Aenderungen. damage_notes enthaelt die Bemerkung zur Uebergabe.
ALTER TABLE delivery_proofs
    ADD COLUMN IF NOT EXISTS signature_png BYTEA,
    ADD COLUMN IF NOT EXISTS signature_sha256 CHAR(64),
    ADD COLUMN IF NOT EXISTS delivered_by_email TEXT NOT NULL DEFAULT '';

-- NOT VALID: gilt fuer jeden neuen Eintrag, ohne einen etwaigen Altbestand abzulehnen.
ALTER TABLE delivery_proofs ADD CONSTRAINT delivery_proofs_complete_check CHECK (
    signature_png IS NOT NULL AND octet_length(signature_png) BETWEEN 1 AND 524288
    AND signature_sha256 IS NOT NULL AND delivered_by IS NOT NULL
    AND recipient_name IS NOT NULL AND btrim(recipient_name) <> ''
) NOT VALID;

CREATE UNIQUE INDEX IF NOT EXISTS idx_delivery_proofs_one_per_order
    ON delivery_proofs(tenant_id, transport_order_id) WHERE signature_png IS NOT NULL;

CREATE FUNCTION reject_delivery_proof_mutation() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'delivery proof is immutable'; END;
$$;
CREATE TRIGGER delivery_proofs_immutable BEFORE UPDATE OR DELETE ON delivery_proofs
    FOR EACH ROW EXECUTE FUNCTION reject_delivery_proof_mutation();

-- Der Liefernachweis erscheint als eigener Eintrag im Fahrtprotokoll.
ALTER TABLE transport_order_events DROP CONSTRAINT IF EXISTS transport_order_events_kind_check;
ALTER TABLE transport_order_events ADD CONSTRAINT transport_order_events_kind_check
    CHECK (kind IN ('created', 'status', 'mileage', 'note', 'proof'));
