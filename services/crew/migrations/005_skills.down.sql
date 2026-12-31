-- Rollback: Remove skills from crew members
DROP INDEX IF EXISTS idx_crew_members_skills;
ALTER TABLE crew_members DROP COLUMN IF EXISTS skills;
