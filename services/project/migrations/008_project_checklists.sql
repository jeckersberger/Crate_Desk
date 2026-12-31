-- One checklist per project. Without a row the project has an empty checklist
-- at revision 0.
CREATE TABLE project_checklists (
    tenant_id UUID NOT NULL,
    project_id UUID PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
    items JSONB NOT NULL DEFAULT '[]'::jsonb CHECK (jsonb_typeof(items) = 'array'),
    revision BIGINT NOT NULL CHECK (revision > 0),
    updated_by UUID NOT NULL,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_project_checklists_tenant ON project_checklists(tenant_id);
