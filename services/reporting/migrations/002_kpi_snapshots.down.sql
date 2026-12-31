-- Rollback: Remove KPI snapshots
DROP INDEX IF EXISTS idx_kpi_tenant_date;
DROP TABLE IF EXISTS kpi_snapshots;
