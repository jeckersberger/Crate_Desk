-- Beträge in Cent als BIGINT, vollständige Belegangaben und echte Belegdateien.
ALTER TABLE expenses ALTER COLUMN amount TYPE BIGINT;
ALTER TABLE expenses
    ADD COLUMN IF NOT EXISTS vat_rate INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS vat_amount BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS tip_amount BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS expense_type VARCHAR(20) NOT NULL DEFAULT 'invoice',
    ADD COLUMN IF NOT EXISTS payment_method VARCHAR(20) NOT NULL DEFAULT 'bank_transfer',
    ADD COLUMN IF NOT EXISTS due_date DATE,
    ADD COLUMN IF NOT EXISTS vendor_vat_id VARCHAR(30),
    ADD COLUMN IF NOT EXISTS vendor_iban VARCHAR(34),
    ADD COLUMN IF NOT EXISTS booking_account VARCHAR(20),
    ADD COLUMN IF NOT EXISTS entertainment_location VARCHAR(255),
    ADD COLUMN IF NOT EXISTS entertainment_reason VARCHAR(500),
    ADD COLUMN IF NOT EXISTS entertainment_guests TEXT,
    ADD COLUMN IF NOT EXISTS rejection_reason TEXT;

UPDATE expenses SET status = 'pending' WHERE status IS NULL;
UPDATE expenses SET currency = 'EUR' WHERE currency IS NULL;
ALTER TABLE expenses ALTER COLUMN status SET NOT NULL, ALTER COLUMN currency SET NOT NULL;

-- Der Dateiinhalt liegt in der Datenbank und damit in der Sicherung (höchstens 10 MB).
ALTER TABLE expense_receipts ALTER COLUMN file_path DROP NOT NULL;
ALTER TABLE expense_receipts ADD COLUMN IF NOT EXISTS content BYTEA
    CHECK (content IS NULL OR octet_length(content) BETWEEN 1 AND 10485760);

CREATE INDEX IF NOT EXISTS idx_expenses_tenant_date ON expenses(tenant_id, expense_date DESC);
CREATE INDEX IF NOT EXISTS idx_expense_receipts_tenant ON expense_receipts(tenant_id, expense_id);
