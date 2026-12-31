-- Rollback: Remove equipment bundles
DROP INDEX IF EXISTS idx_bundle_items;
DROP INDEX IF EXISTS idx_bundles_tenant;
DROP TABLE IF EXISTS equipment_bundle_items;
DROP TABLE IF EXISTS equipment_bundles;
