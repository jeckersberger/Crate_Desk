ALTER TABLE equipment ADD COLUMN stock_revision BIGINT NOT NULL DEFAULT 0 CHECK (stock_revision >= 0);
CREATE FUNCTION advance_equipment_stock_revision() RETURNS TRIGGER AS $$
BEGIN
    IF ROW(NEW.quantity_total,NEW.quantity_available,NEW.quantity_blocked,NEW.condition,NEW.status,NEW.is_active)
       IS DISTINCT FROM ROW(OLD.quantity_total,OLD.quantity_available,OLD.quantity_blocked,OLD.condition,OLD.status,OLD.is_active) THEN
        NEW.stock_revision := OLD.stock_revision + 1;
    END IF;
    RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TRIGGER trg_equipment_stock_revision BEFORE UPDATE ON equipment
    FOR EACH ROW EXECUTE FUNCTION advance_equipment_stock_revision();
CREATE INDEX equipment_history_stock ON equipment_history(tenant_id,equipment_id,created_at DESC,id DESC)
    WHERE action IN ('stock.reconcile_stock','stock.release_repaired');
