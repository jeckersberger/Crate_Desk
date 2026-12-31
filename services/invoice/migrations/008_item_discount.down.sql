-- Rollback: Remove item-level discount columns
ALTER TABLE invoice_items DROP COLUMN IF EXISTS discount_pct;
ALTER TABLE quote_items DROP COLUMN IF EXISTS discount_pct;
