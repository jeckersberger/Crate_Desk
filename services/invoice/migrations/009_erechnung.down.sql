-- Rollback: Remove E-Rechnung columns
ALTER TABLE invoices DROP COLUMN IF EXISTS leitweg_id;
ALTER TABLE invoices DROP COLUMN IF EXISTS e_invoice_format;
ALTER TABLE invoices DROP COLUMN IF EXISTS e_invoice_xml;
ALTER TABLE invoices DROP COLUMN IF EXISTS e_invoice_sent_at;
ALTER TABLE invoices DROP COLUMN IF EXISTS customer_reference;
ALTER TABLE invoices DROP COLUMN IF EXISTS purchase_order_number;
