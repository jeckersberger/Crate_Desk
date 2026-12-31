-- Skonto: vereinbarte Bedingungen auf Angebot und Rechnung sowie der bei einer Zahlung
-- tatsächlich gewährte Abzug. Er mindert das Entgelt (§ 17 UStG), deshalb steht seine
-- Umsatzsteuer mit bei der Zahlung.
ALTER TABLE invoices ADD COLUMN cash_discount_pct  BIGINT  NOT NULL DEFAULT 0 CHECK (cash_discount_pct BETWEEN 0 AND 2000);
ALTER TABLE invoices ADD COLUMN cash_discount_days INTEGER NOT NULL DEFAULT 0 CHECK (cash_discount_days BETWEEN 0 AND 365);
ALTER TABLE invoices ADD COLUMN amount_discounted  BIGINT  NOT NULL DEFAULT 0 CHECK (amount_discounted >= 0);
ALTER TABLE quotes   ADD COLUMN cash_discount_pct  BIGINT  NOT NULL DEFAULT 0 CHECK (cash_discount_pct BETWEEN 0 AND 2000);
ALTER TABLE quotes   ADD COLUMN cash_discount_days INTEGER NOT NULL DEFAULT 0 CHECK (cash_discount_days BETWEEN 0 AND 365);
ALTER TABLE payments ADD COLUMN discount     BIGINT NOT NULL DEFAULT 0;
ALTER TABLE payments ADD COLUMN discount_vat BIGINT NOT NULL DEFAULT 0;

-- Wie Migration 018, zusätzlich darf sich amount_discounted nach dem Abschluss ändern.
CREATE OR REPLACE FUNCTION protect_finalized_invoice() RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE mutable CONSTANT TEXT[] := ARRAY['status','amount_paid','amount_credited','amount_discounted','updated_at','sent_at','quote_id','e_invoice_sent_at'];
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
