-- Fester Kundenrabatt in Basispunkten (1000 = 10 %), wird in neuen Angeboten und Rechnungen vorgeschlagen.
ALTER TABLE customers
    ADD COLUMN IF NOT EXISTS discount_bp INTEGER NOT NULL DEFAULT 0
    CONSTRAINT customers_discount_bp_range CHECK (discount_bp BETWEEN 0 AND 10000);
