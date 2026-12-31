-- Freigegebene Ausgaben sind festgeschrieben (GoBD): Korrigiert wird durch Storno
-- mit Grund und Neuerfassung, der ursprüngliche Beleg bleibt samt Datei erhalten.
ALTER TABLE expenses
    ADD COLUMN IF NOT EXISTS cancellation_reason TEXT,
    ADD COLUMN IF NOT EXISTS cancelled_by UUID,
    ADD COLUMN IF NOT EXISTS cancelled_at TIMESTAMPTZ;

CREATE OR REPLACE FUNCTION protect_booked_expense() RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE mutable TEXT[] := ARRAY['status','cancellation_reason','cancelled_by','cancelled_at','updated_at'];
BEGIN
    IF OLD.status NOT IN ('approved', 'cancelled') THEN
        RETURN CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'expense % is booked and cannot be deleted', OLD.id USING ERRCODE = 'restrict_violation';
    END IF;
    IF OLD.status = 'cancelled' OR NEW.status <> 'cancelled' OR COALESCE(NEW.cancellation_reason, '') = ''
       OR (to_jsonb(NEW) - mutable) IS DISTINCT FROM (to_jsonb(OLD) - mutable) THEN
        RAISE EXCEPTION 'expense % is booked and immutable', OLD.id USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END;
$$;
DROP TRIGGER IF EXISTS trg_expenses_immutable ON expenses;
CREATE TRIGGER trg_expenses_immutable BEFORE UPDATE OR DELETE ON expenses
    FOR EACH ROW EXECUTE FUNCTION protect_booked_expense();

-- Zu einem festgeschriebenen Beleg dürfen Dateien nur noch hinzukommen.
CREATE OR REPLACE FUNCTION protect_booked_receipt() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF EXISTS (SELECT 1 FROM expenses WHERE id = OLD.expense_id AND status IN ('approved', 'cancelled')) THEN
        RAISE EXCEPTION 'receipt % belongs to a booked expense', OLD.id USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
END;
$$;
DROP TRIGGER IF EXISTS trg_expense_receipts_immutable ON expense_receipts;
CREATE TRIGGER trg_expense_receipts_immutable BEFORE UPDATE OR DELETE ON expense_receipts
    FOR EACH ROW EXECUTE FUNCTION protect_booked_receipt();

-- Empfangene E-Rechnungen bleiben, wie sie eingegangen sind.
CREATE OR REPLACE FUNCTION protect_incoming_invoice() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    RAISE EXCEPTION 'incoming invoice % is immutable', OLD.id USING ERRCODE = 'restrict_violation';
END;
$$;
DROP TRIGGER IF EXISTS trg_incoming_invoices_immutable ON incoming_invoices;
CREATE TRIGGER trg_incoming_invoices_immutable BEFORE UPDATE ON incoming_invoices
    FOR EACH ROW EXECUTE FUNCTION protect_incoming_invoice();
