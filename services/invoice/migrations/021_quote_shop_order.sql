-- A quote made from a web shop order names it, so accepting the order twice
-- cannot create a second quote.
ALTER TABLE quotes ADD COLUMN shop_order_id UUID;
CREATE UNIQUE INDEX idx_quotes_shop_order ON quotes (tenant_id, shop_order_id) WHERE shop_order_id IS NOT NULL;
