ALTER TABLE equipment ADD COLUMN quantity_in_transit INTEGER NOT NULL DEFAULT 0 CHECK(quantity_in_transit>=0);
CREATE OR REPLACE FUNCTION advance_equipment_stock_revision() RETURNS TRIGGER AS $$
BEGIN
 IF ROW(NEW.quantity_total,NEW.quantity_available,NEW.quantity_blocked,NEW.quantity_in_transit,NEW.condition,NEW.status,NEW.is_active)
 IS DISTINCT FROM ROW(OLD.quantity_total,OLD.quantity_available,OLD.quantity_blocked,OLD.quantity_in_transit,OLD.condition,OLD.status,OLD.is_active) THEN
  NEW.stock_revision := OLD.stock_revision+1;
 END IF;
 RETURN NEW;
END;
$$ LANGUAGE plpgsql;
CREATE TABLE stock_transfers (
 tenant_id UUID NOT NULL,id UUID NOT NULL,header JSONB NOT NULL,last_receipt JSONB,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),PRIMARY KEY(tenant_id,id)
);
CREATE TABLE stock_transfer_lines (
 tenant_id UUID NOT NULL,transfer_id UUID NOT NULL,id UUID NOT NULL,equipment_id UUID NOT NULL,
 quantity_in_transit INTEGER NOT NULL DEFAULT 0 CHECK(quantity_in_transit>=0),line JSONB NOT NULL,
 PRIMARY KEY(tenant_id,transfer_id,id),
 FOREIGN KEY(tenant_id,transfer_id) REFERENCES stock_transfers(tenant_id,id),
 FOREIGN KEY(tenant_id,equipment_id) REFERENCES equipment(tenant_id,id)
);
CREATE INDEX stock_transfer_custody ON stock_transfer_lines(tenant_id,equipment_id) WHERE quantity_in_transit>0;
CREATE INDEX stock_transfers_recent ON stock_transfers(tenant_id,created_at DESC,id DESC);
CREATE TABLE stock_transfer_audit (
 tenant_id UUID NOT NULL,transfer_id UUID NOT NULL,operation_id UUID NOT NULL,actor_id UUID NOT NULL,
 action TEXT NOT NULL,command JSONB NOT NULL,result JSONB NOT NULL,created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
 PRIMARY KEY(tenant_id,operation_id),FOREIGN KEY(tenant_id,transfer_id) REFERENCES stock_transfers(tenant_id,id)
);
