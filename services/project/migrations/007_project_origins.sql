-- Budgets are stored in cents. INTEGER ended at about 21 million euros and
-- turned larger, valid budgets into a server error.
ALTER TABLE projects ALTER COLUMN budget TYPE BIGINT;

-- A project created from an accepted quote. One quote yields one project.
ALTER TABLE projects ADD COLUMN quote_id UUID;
CREATE UNIQUE INDEX projects_quote ON projects(tenant_id, quote_id) WHERE quote_id IS NOT NULL;

-- Projects created from another project ('copy', source_id = operation) or from
-- a quote ('quote', source_id = quote). The plan is frozen with the project, so
-- an interrupted transfer continues with the same material. result stays NULL
-- until the whole plan has been worked off.
CREATE TABLE project_creations (
 tenant_id UUID NOT NULL,
 kind TEXT NOT NULL CHECK (kind IN ('copy','quote')),
 source_id UUID NOT NULL,
 project_id UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
 request_hash TEXT NOT NULL,
 plan JSONB NOT NULL,
 result JSONB,
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY(tenant_id, kind, source_id)
);
CREATE INDEX project_creations_project ON project_creations(project_id);
