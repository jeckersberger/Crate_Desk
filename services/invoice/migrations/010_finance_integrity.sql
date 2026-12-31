-- Invoice Service: Migration 010
-- Lückenlose Nummern erst beim Abschluss, Steuer je Position, Unveränderlichkeit,
-- Projekt-/Kundenbezug, Bankimport ohne Doppelungen, Mahnungen mit Versandart.

-- 1. Rechnungen ------------------------------------------------------------
-- Entwürfe haben keine Nummer mehr; sie wird beim Abschluss in derselben
-- Transaktion vergeben. Alte Entwürfe behalten ihre bereits vergebene Nummer.
ALTER TABLE invoices ALTER COLUMN invoice_number DROP NOT NULL;
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS project_id UUID;
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS customer_id UUID;
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS quote_id UUID REFERENCES quotes(id) ON DELETE SET NULL;
-- Rabatt auf die ganze Rechnung in Basispunkten (1000 = 10 %)
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS discount_pct BIGINT NOT NULL DEFAULT 0;
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS partial_percentage INT;
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS issuer_snapshot JSONB;
ALTER TABLE invoices ADD COLUMN IF NOT EXISTS sent_at TIMESTAMPTZ;
CREATE INDEX IF NOT EXISTS idx_invoices_project ON invoices(tenant_id, project_id) WHERE project_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_invoices_original ON invoices(original_invoice_id) WHERE original_invoice_id IS NOT NULL;

-- Bisher galt der Steuersatz der Rechnung für alle Positionen.
UPDATE invoice_items i SET vat_rate = v.vat_rate
  FROM invoices v
 WHERE v.id = i.invoice_id
   AND (v.status <> 'draft' OR COALESCE(i.vat_rate, 0) = 0);
UPDATE invoice_items i SET vat_rate = 0
  FROM invoices v
 WHERE v.id = i.invoice_id AND v.kleinunternehmer;
ALTER TABLE invoice_items ALTER COLUMN vat_rate SET NOT NULL;
ALTER TABLE invoice_items ALTER COLUMN unit SET DEFAULT 'Stück';

-- 2. Angebote --------------------------------------------------------------
-- Rabatte standen in ganzen Prozent, bei Rechnungen in Basispunkten.
UPDATE quotes SET discount_pct = discount_pct * 100 WHERE discount_pct BETWEEN 1 AND 100;
UPDATE quote_items SET discount_pct = discount_pct * 100 WHERE discount_pct BETWEEN 1 AND 100;
ALTER TABLE quote_items ADD COLUMN IF NOT EXISTS vat_rate BIGINT;
UPDATE quote_items i SET vat_rate = CASE WHEN q.kleinunternehmer THEN 0 ELSE q.vat_rate END
  FROM quotes q WHERE q.id = i.quote_id AND i.vat_rate IS NULL;
ALTER TABLE quote_items ALTER COLUMN vat_rate SET DEFAULT 1900;
ALTER TABLE quote_items ALTER COLUMN vat_rate SET NOT NULL;
ALTER TABLE quote_items ALTER COLUMN unit SET DEFAULT 'Stück';
ALTER TABLE quotes ADD COLUMN IF NOT EXISTS customer_id UUID;
ALTER TABLE quotes ADD COLUMN IF NOT EXISTS issuer_snapshot JSONB;
ALTER TABLE quotes ALTER COLUMN outro_text SET DEFAULT 'Wir freuen uns auf Ihre Rückmeldung.';
UPDATE quotes SET outro_text = 'Wir freuen uns auf Ihre Rückmeldung.'
 WHERE status = 'draft' AND outro_text = 'Wir freuen uns auf Ihre Rueckmeldung.';
CREATE INDEX IF NOT EXISTS idx_quotes_project ON quotes(tenant_id, project_id) WHERE project_id IS NOT NULL;

-- 3. Mahnwesen -------------------------------------------------------------
ALTER TABLE dunning_entries ADD COLUMN IF NOT EXISTS delivery TEXT;
ALTER TABLE dunning_entries ADD COLUMN IF NOT EXISTS sent_to TEXT;
-- Bisherige Einträge wurden mit Versandzeit, aber Status "pending" abgelegt.
UPDATE dunning_entries SET status = 'sent', delivery = 'manual'
 WHERE status = 'pending' AND sent_at IS NOT NULL;
UPDATE dunning_entries d SET status = 'cancelled'
  FROM (SELECT id, row_number() OVER (PARTITION BY invoice_id, level ORDER BY created_at, id) AS n
          FROM dunning_entries WHERE status <> 'cancelled') x
 WHERE x.id = d.id AND x.n > 1;
CREATE UNIQUE INDEX IF NOT EXISTS dunning_entries_one_per_level
    ON dunning_entries(invoice_id, level) WHERE status <> 'cancelled';

-- 4. Bankabgleich ----------------------------------------------------------
ALTER TABLE bank_transactions ADD COLUMN IF NOT EXISTS fingerprint TEXT;
UPDATE bank_transactions b SET fingerprint = x.fp
  FROM (SELECT id, encode(sha256(convert_to(concat_ws('|', k, row_number() OVER (PARTITION BY tenant_id, k ORDER BY created_at, id)), 'UTF8')), 'hex') AS fp
          FROM (SELECT id, tenant_id, created_at,
                       concat_ws('|', to_char(booking_date, 'YYYY-MM-DD'), COALESCE(to_char(value_date, 'YYYY-MM-DD'), ''),
                                 amount::text, COALESCE(currency, ''), COALESCE(reference, ''),
                                 COALESCE(counterparty_name, ''), COALESCE(counterparty_iban, '')) AS k
                  FROM bank_transactions) s) x
 WHERE x.id = b.id AND b.fingerprint IS NULL;
ALTER TABLE bank_transactions ALTER COLUMN fingerprint SET NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS bank_transactions_fingerprint ON bank_transactions(tenant_id, fingerprint);

-- 5. Unveränderlichkeit abgeschlossener Rechnungen (GoBD) ------------------
CREATE FUNCTION protect_finalized_invoice() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        IF OLD.status <> 'draft' OR OLD.invoice_number IS NOT NULL THEN
            RAISE EXCEPTION 'invoice % is immutable and cannot be deleted', OLD.id USING ERRCODE = 'restrict_violation';
        END IF;
        RETURN OLD;
    END IF;
    IF OLD.status = 'draft' THEN
        RETURN NEW;
    END IF;
    IF NEW.status = 'draft'
       OR (to_jsonb(NEW) - ARRAY['status','amount_paid','updated_at','sent_at','quote_id','e_invoice_format','e_invoice_xml','e_invoice_sent_at'])
          IS DISTINCT FROM
          (to_jsonb(OLD) - ARRAY['status','amount_paid','updated_at','sent_at','quote_id','e_invoice_format','e_invoice_xml','e_invoice_sent_at']) THEN
        RAISE EXCEPTION 'invoice % is immutable', OLD.id USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END;
$$;
CREATE TRIGGER trg_invoices_immutable BEFORE UPDATE OR DELETE ON invoices
    FOR EACH ROW EXECUTE FUNCTION protect_finalized_invoice();

CREATE FUNCTION protect_finalized_invoice_items() RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE parent UUID;
BEGIN
    parent := CASE WHEN TG_OP = 'DELETE' THEN OLD.invoice_id ELSE NEW.invoice_id END;
    IF EXISTS (SELECT 1 FROM invoices WHERE id = parent AND status <> 'draft')
       OR (TG_OP = 'UPDATE' AND OLD.invoice_id <> NEW.invoice_id) THEN
        RAISE EXCEPTION 'items of invoice % are immutable', parent USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
END;
$$;
CREATE TRIGGER trg_invoice_items_immutable BEFORE INSERT OR UPDATE OR DELETE ON invoice_items
    FOR EACH ROW EXECUTE FUNCTION protect_finalized_invoice_items();
