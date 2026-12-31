-- Gestaltung der Belege je Firma. Alle Tabellen sind neu; vorhandene Belege behalten
-- ihr bisheriges Aussehen, weil es zu ihnen keine festgeschriebene Gestaltung gibt.
CREATE TABLE IF NOT EXISTS document_layouts (
    tenant_id   UUID PRIMARY KEY,
    revision    BIGINT NOT NULL CHECK (revision > 0),
    settings    JSONB NOT NULL CHECK (jsonb_typeof(settings) = 'object'),
    updated_by  UUID NOT NULL,
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Logos in festgeschriebenen Belegen. Jede Fassung liegt je Firma genau einmal vor.
CREATE TABLE IF NOT EXISTS document_logos (
    tenant_id   UUID NOT NULL,
    logo_id     TEXT NOT NULL CHECK (logo_id ~ '^[0-9a-f]{64}$'),
    image       BYTEA NOT NULL CHECK (octet_length(image) BETWEEN 1 AND 5242880),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, logo_id)
);

-- Die beim Abschluss oder Versand verwendete Gestaltung eines Belegs.
CREATE TABLE IF NOT EXISTS document_snapshots (
    tenant_id       UUID NOT NULL,
    document_id     UUID NOT NULL,
    kind            TEXT NOT NULL CHECK (kind IN ('invoice', 'quote')),
    layout_revision BIGINT NOT NULL,
    logo_id         TEXT,
    layout          JSONB NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (tenant_id, document_id),
    FOREIGN KEY (tenant_id, logo_id) REFERENCES document_logos (tenant_id, logo_id)
);

-- Wer einen Beleg angelegt hat, als Ansprechpartner auf dem Ausdruck.
CREATE TABLE IF NOT EXISTS document_authors (
    tenant_id    UUID NOT NULL,
    document_id  UUID NOT NULL,
    name         TEXT NOT NULL,
    phone        TEXT NOT NULL DEFAULT '',
    email        TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (tenant_id, document_id)
);

-- Versendete Mahnschreiben, genau wie der Kunde sie erhalten hat.
CREATE TABLE IF NOT EXISTS dunning_letters (
    dunning_id  UUID PRIMARY KEY REFERENCES dunning_entries (id),
    tenant_id   UUID NOT NULL,
    pdf         BYTEA NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE OR REPLACE FUNCTION protect_archived_document() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'archived document data in % is immutable', TG_TABLE_NAME USING ERRCODE = 'restrict_violation';
END;
$$;

CREATE TRIGGER trg_document_logos_immutable BEFORE UPDATE OR DELETE ON document_logos
    FOR EACH ROW EXECUTE FUNCTION protect_archived_document();
CREATE TRIGGER trg_dunning_letters_immutable BEFORE UPDATE OR DELETE ON dunning_letters
    FOR EACH ROW EXECUTE FUNCTION protect_archived_document();

-- Rechnungen: nur vor dem Abschluss und danach nie mehr änderbar. Angebote dürfen zurück
-- in den Entwurf und geben dann ihre Gestaltung wieder frei.
CREATE OR REPLACE FUNCTION protect_document_snapshot() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'INSERT' THEN
        IF NEW.kind = 'invoice' AND NOT EXISTS (
            SELECT 1 FROM invoices WHERE id = NEW.document_id AND tenant_id = NEW.tenant_id AND status = 'draft') THEN
            RAISE EXCEPTION 'layout of invoice % can only be set before finalisation', NEW.document_id USING ERRCODE = 'restrict_violation';
        END IF;
        RETURN NEW;
    END IF;
    IF TG_OP = 'UPDATE' OR OLD.kind = 'invoice' THEN
        RAISE EXCEPTION 'layout of document % is immutable', OLD.document_id USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN OLD;
END;
$$;
CREATE TRIGGER trg_document_snapshots_immutable BEFORE INSERT OR UPDATE OR DELETE ON document_snapshots
    FOR EACH ROW EXECUTE FUNCTION protect_document_snapshot();
