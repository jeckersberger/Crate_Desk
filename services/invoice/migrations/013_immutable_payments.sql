-- Zahlungen sind festgeschrieben (GoBD): Eine Korrektur ist eine Gegenbuchung,
-- die ursprüngliche Zahlung bleibt sichtbar.
ALTER TABLE payments ADD COLUMN IF NOT EXISTS reverses_payment_id UUID UNIQUE REFERENCES payments(id);
ALTER TABLE payments ADD COLUMN IF NOT EXISTS bank_transaction_id UUID REFERENCES bank_transactions(id);

-- Bisherige Zahlungen aus dem Bankabgleich, soweit die Zuordnung eindeutig ist.
WITH candidates AS (
    SELECT p.id AS payment_id, b.id AS bank_id,
           COUNT(*) OVER (PARTITION BY p.id) AS banks, COUNT(*) OVER (PARTITION BY b.id) AS payments
      FROM payments p JOIN bank_transactions b
        ON b.tenant_id = p.tenant_id AND b.matched_invoice_id = p.invoice_id AND b.match_confidence = 'confirmed'
       AND b.booking_date = p.payment_date AND b.amount >= p.amount
     WHERE p.payment_method = 'bank_transfer' AND p.reference LIKE 'Bankbuchung vom %'
)
UPDATE payments p SET bank_transaction_id = c.bank_id
  FROM candidates c WHERE c.payment_id = p.id AND c.banks = 1 AND c.payments = 1;

CREATE OR REPLACE FUNCTION protect_payment() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'payment % is immutable', OLD.id USING ERRCODE = 'restrict_violation';
END;
$$;
DROP TRIGGER IF EXISTS trg_payments_immutable ON payments;
CREATE TRIGGER trg_payments_immutable BEFORE UPDATE OR DELETE ON payments
    FOR EACH ROW EXECUTE FUNCTION protect_payment();

-- Importierte Bankbuchungen: Nur die Zuordnung zur Rechnung darf sich ändern.
CREATE OR REPLACE FUNCTION protect_bank_transaction() RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE mutable TEXT[] := ARRAY['matched_invoice_id','match_confidence'];
BEGIN
    IF TG_OP = 'DELETE' OR (to_jsonb(NEW) - mutable) IS DISTINCT FROM (to_jsonb(OLD) - mutable) THEN
        RAISE EXCEPTION 'bank transaction % is immutable', OLD.id USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_bank_transactions_immutable ON bank_transactions;
CREATE TRIGGER trg_bank_transactions_immutable BEFORE UPDATE OR DELETE ON bank_transactions
    FOR EACH ROW EXECUTE FUNCTION protect_bank_transaction();
