-- Devices another CrateDesk company lends to this one. They are ordinary rows of
-- the stock, so projects, packing lists and scans work as usual, but they belong
-- to the partner: usable only between loan_from and loan_until, and identified by
-- the partner's codes, which may be the same as own ones.
ALTER TABLE equipment
    ADD COLUMN loan_id UUID,
    ADD COLUMN loan_partner VARCHAR(255),
    ADD COLUMN loan_from TIMESTAMPTZ,
    ADD COLUMN loan_until TIMESTAMPTZ,
    ADD COLUMN loan_barcode VARCHAR(255),
    ADD COLUMN loan_rfid VARCHAR(255),
    ADD COLUMN loan_serial VARCHAR(255);

-- Whatever only makes sense for own stock is impossible for them at any place.
ALTER TABLE equipment ADD CONSTRAINT equipment_loan CHECK (
    (loan_id IS NULL AND loan_partner IS NULL AND loan_from IS NULL AND loan_until IS NULL
        AND loan_barcode IS NULL AND loan_rfid IS NULL AND loan_serial IS NULL)
    OR (loan_id IS NOT NULL AND loan_partner IS NOT NULL AND loan_from IS NOT NULL AND loan_until > loan_from
        AND barcode IS NULL AND rfid_tag IS NULL AND serial_number IS NULL AND category_id IS NULL AND equipment_type_id IS NULL
        AND kind = 'device' AND minimum_stock = 0 AND NOT shop_visible
        AND COALESCE(purchase_price, 0) = 0 AND COALESCE(replacement_value, 0) = 0));

CREATE INDEX equipment_loans ON equipment(tenant_id, loan_id) WHERE loan_id IS NOT NULL;
CREATE INDEX equipment_loan_barcodes ON equipment(tenant_id, loan_barcode) WHERE loan_barcode IS NOT NULL AND is_active;
CREATE INDEX equipment_loan_tags ON equipment(tenant_id, loan_rfid) WHERE loan_rfid IS NOT NULL AND is_active;
CREATE INDEX equipment_loan_serials ON equipment(tenant_id, loan_serial) WHERE loan_serial IS NOT NULL AND is_active;
