-- Normalize the historical name of the inquiry state without changing project
-- metadata or its last business update time. The migration runner holds one
-- transaction, so the table lock protects the temporary trigger suspension.
ALTER TABLE projects DISABLE TRIGGER trg_projects_updated_at;
UPDATE projects SET status = 'inquiry' WHERE status = 'draft';
ALTER TABLE projects ENABLE TRIGGER trg_projects_updated_at;
