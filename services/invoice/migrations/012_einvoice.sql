-- Invoice Service: Migration 012
-- E-Rechnung nach EN 16931 (XRechnung und ZUGFeRD). Die Spalten leitweg_id,
-- customer_reference, purchase_order_number, e_invoice_format und e_invoice_xml
-- stammen aus Migration 009 und wurden bisher nicht benutzt.

-- Getrennte Anschrift; customer_address bleibt der gedruckte Text.
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS customer_street VARCHAR(200);
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS customer_address_extra VARCHAR(200);
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS customer_zip VARCHAR(20);
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS customer_city VARCHAR(100);
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS customer_country VARCHAR(2);
-- Elektronische Adresse des Kunden mit Kennung aus der EAS-Codeliste
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS customer_electronic_address VARCHAR(255);
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS customer_electronic_address_scheme VARCHAR(4);
-- Zahlungsart nach UNTDID 4461
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS payment_means_code VARCHAR(3) NOT NULL DEFAULT '58';
-- Steuerkategorie (UNTDID 5305) und Grund für Positionen ohne Umsatzsteuer
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS tax_exemption_category VARCHAR(2);
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS tax_exemption_reason VARCHAR(500);
-- Steuerhinweis, wie er beim Abschluss in PDF und XML stand
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS tax_note TEXT;

UPDATE invoices SET e_invoice_format = NULL, e_invoice_xml = NULL
 WHERE status = 'draft' AND (e_invoice_format IS NOT NULL OR e_invoice_xml IS NOT NULL);
ALTER TABLE invoices ADD CONSTRAINT invoices_e_invoice_format
    CHECK (e_invoice_format IS NULL OR e_invoice_format IN ('zugferd', 'xrechnung')) NOT VALID;

-- Entwürfe mit eindeutiger deutscher Anschrift gleich aufteilen.
UPDATE invoices i SET customer_address_extra = left(replace(p.parts[1], E'\n', ', '), 200), customer_street = left(btrim(p.parts[2]), 200),
       customer_zip = p.parts[3], customer_city = left(btrim(p.parts[4]), 100), customer_country = 'DE'
  FROM (SELECT id, regexp_match(btrim(replace(customer_address, E'\r', ''), E' \n'), '^(?:([\s\S]+)\n)?([^\n]+)\n(\d{5}) +([^\n]+)$') AS parts
          FROM invoices WHERE status = 'draft') p
 WHERE p.id = i.id AND p.parts IS NOT NULL;

-- Abgeschlossene Rechnungen: Format und XML sind jetzt ebenfalls unveränderlich.
CREATE OR REPLACE FUNCTION protect_finalized_invoice() RETURNS TRIGGER LANGUAGE plpgsql AS $$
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
    IF NEW.status = 'draft'
       OR (to_jsonb(NEW) - ARRAY['status','amount_paid','updated_at','sent_at','quote_id','e_invoice_sent_at'])
          IS DISTINCT FROM
          (to_jsonb(OLD) - ARRAY['status','amount_paid','updated_at','sent_at','quote_id','e_invoice_sent_at']) THEN
        RAISE EXCEPTION 'invoice % is immutable', OLD.id USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END;
$$;
