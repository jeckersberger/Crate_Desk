DROP INDEX IF EXISTS equipment_history_stock;
CREATE INDEX equipment_history_stock ON equipment_history(tenant_id,equipment_id,created_at DESC,id DESC)
    WHERE action IN ('rental.checkout','rental.checkin','stock.reconcile_stock','stock.release_repaired','stock.count_completed','stock.transfer_dispatched','stock.transfer_received','stock.transfer_returned','stock.transfer_loss');
