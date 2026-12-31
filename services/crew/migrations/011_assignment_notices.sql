-- Merkt vor, dass die eingeteilte Person noch zu benachrichtigen ist. Der Vermerk
-- entsteht zusammen mit der Änderung und verschwindet erst nach der Zustellung.
ALTER TABLE crew_assignments
    ADD COLUMN project_name TEXT,
    ADD COLUMN notice VARCHAR(10) CHECK (notice IN ('new', 'changed')),
    ADD COLUMN notice_at TIMESTAMPTZ,
    ADD CONSTRAINT crew_assignments_notice_complete CHECK ((notice IS NULL) = (notice_at IS NULL));

CREATE INDEX idx_crew_assignments_notice ON crew_assignments (notice_at) WHERE notice IS NOT NULL;
CREATE INDEX idx_crew_assignments_start ON crew_assignments (start_date);
