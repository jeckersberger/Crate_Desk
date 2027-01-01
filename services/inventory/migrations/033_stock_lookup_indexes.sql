-- Every stock calculation asks for the prepared and loaded quantity of a device.
-- Without these indexes that reads all packing and case lines ever written.
CREATE INDEX IF NOT EXISTS rental_packing_equipment ON rental_packing_items(tenant_id, equipment_id) WHERE status = 'active';
CREATE INDEX IF NOT EXISTS case_dispatch_lines_prepared ON case_dispatch_lines(tenant_id, equipment_id) WHERE prepared > 0;
