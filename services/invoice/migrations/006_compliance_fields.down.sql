-- Rollback: Remove §14 UStG compliance columns
ALTER TABLE invoices DROP COLUMN IF EXISTS issuer_tax_number;
ALTER TABLE invoices DROP COLUMN IF EXISTS issuer_vat_id;
ALTER TABLE invoices DROP COLUMN IF EXISTS performance_date;
ALTER TABLE invoices DROP COLUMN IF EXISTS customer_vat_id;
ALTER TABLE invoices DROP COLUMN IF EXISTS is_reverse_charge;
ALTER TABLE invoices DROP COLUMN IF EXISTS original_invoice_id;
ALTER TABLE invoices DROP COLUMN IF EXISTS cancellation_reason;
