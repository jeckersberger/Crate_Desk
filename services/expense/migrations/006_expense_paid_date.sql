-- Für die Einnahmen-Überschuss-Rechnung zählt der Tag der Zahlung, nicht das Belegdatum.
ALTER TABLE expenses ADD COLUMN IF NOT EXISTS paid_date DATE;
CREATE INDEX IF NOT EXISTS idx_expenses_tenant_paid ON expenses(tenant_id, paid_date);

-- Ein festgeschriebener Beleg darf genau einmal seinen Zahltag erhalten; danach ist auch dieser fest.
CREATE OR REPLACE FUNCTION protect_booked_expense() RETURNS TRIGGER LANGUAGE plpgsql AS $$
DECLARE mutable TEXT[] := ARRAY['status','cancellation_reason','cancelled_by','cancelled_at','updated_at'];
BEGIN
    IF OLD.status NOT IN ('approved', 'cancelled') THEN
        RETURN CASE WHEN TG_OP = 'DELETE' THEN OLD ELSE NEW END;
    END IF;
    IF TG_OP = 'DELETE' THEN
        RAISE EXCEPTION 'expense % is booked and cannot be deleted', OLD.id USING ERRCODE = 'restrict_violation';
    END IF;
    IF OLD.status = 'approved' AND NEW.status = 'approved' AND OLD.paid_date IS NULL AND NEW.paid_date IS NOT NULL
       AND (to_jsonb(NEW) - ARRAY['paid_date','updated_at']) IS NOT DISTINCT FROM (to_jsonb(OLD) - ARRAY['paid_date','updated_at']) THEN
        RETURN NEW;
    END IF;
    IF OLD.status = 'cancelled' OR NEW.status <> 'cancelled' OR COALESCE(NEW.cancellation_reason, '') = ''
       OR (to_jsonb(NEW) - mutable) IS DISTINCT FROM (to_jsonb(OLD) - mutable) THEN
        RAISE EXCEPTION 'expense % is booked and immutable', OLD.id USING ERRCODE = 'restrict_violation';
    END IF;
    RETURN NEW;
END;
$$;
