-- Rollback: Remove warehouse transfers
DROP INDEX IF EXISTS idx_warehouse_transfer_items;
DROP INDEX IF EXISTS idx_warehouse_transfers_tenant;
DROP TABLE IF EXISTS warehouse_transfer_items;
DROP TABLE IF EXISTS warehouse_transfers;
