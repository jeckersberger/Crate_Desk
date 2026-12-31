-- Schlussrechnung: volle Leistung abzüglich der bereits gestellten Abschläge (§ 14 Abs. 5 UStG).
-- deductions hält je abgezogenem Beleg Nummer, Datum, Netto und Steuer je Satz fest; total_* ist
-- der verbleibende Rest. Gutschriften nutzen das Feld nur für den Rundungsausgleich der Steuer.
ALTER TABLE invoices ADD COLUMN deductions JSONB CHECK (deductions IS NULL OR jsonb_typeof(deductions) = 'array');
-- Höchstens eine gültige Schlussrechnung je Auftrag, auch bei doppelten Klicks.
CREATE UNIQUE INDEX invoices_one_final ON invoices (original_invoice_id)
    WHERE invoice_type = 'final' AND status <> 'cancelled';
-- Summe der abgeschlossenen Gutschriften zu einer Rechnung, geführt wie amount_paid.
ALTER TABLE invoices ADD COLUMN amount_credited BIGINT NOT NULL DEFAULT 0 CHECK (amount_credited >= 0);

-- Wie Migration 012, zusätzlich darf sich amount_credited nach dem Abschluss ändern.
CREATE OR REPLACE FUNCTION protect_finalized_invoice() RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE mutable CONSTANT TEXT[] := ARRAY['status','amount_paid','amount_credited','updated_at','sent_at','quote_id','e_invoice_sent_at'];
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF OLD.status <> 'draft' OR OLD.invoice_number IS NOT NULL THEN
            RAISE EXCEPTION 'invoice % is immutable and cannot be deleted', OLD.id USING ERRCODE = 'restrict_violation';
        END IF;
        RETURN OLD;
    END IF;
    IF OLD.status = 'draft' THEN
        IF NEW.status <> 'draft' AND NEW.e_invoice_format IS NOT NULL AND NEW.e_invoice_xml IS NULL THEN
            RAISE EXCEPTION 'invoice % needs its e-invoice before it is finalized', OLD.id USING ERRCODE = 'restrict_violation';
        END IF;
        RETURN NEW;
    END IF;
    IF NEW.status = 'draft' OR (to_jsonb(NEW) - mutable) IS DISTINCT FROM (to_jsonb(OLD) - mutable) THEN
        RAISE EXCEPTION 'invoice % is immutable', OLD.id USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END;
$$;
