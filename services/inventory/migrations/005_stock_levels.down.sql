-- Rollback: Remove stock level alerts
DROP INDEX IF EXISTS idx_stock_alerts_unique;
DROP INDEX IF EXISTS idx_stock_alerts_tenant;
DROP TABLE IF EXISTS stock_level_alerts;
