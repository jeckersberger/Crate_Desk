-- Rollback: Remove crew availability blocks
DROP INDEX IF EXISTS idx_crew_availability_blocks_dates;
DROP INDEX IF EXISTS idx_crew_availability_blocks_tenant;
DROP TABLE IF EXISTS crew_availability_blocks;
