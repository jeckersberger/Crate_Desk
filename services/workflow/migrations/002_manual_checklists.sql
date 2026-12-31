-- Ablaeufe sind Checklisten, deren Schritte Menschen abhaken. Bisherige Vorlagen
-- gaben Schritte als "system" aus, obwohl nichts sie ausgefuehrt hat; das wird in
-- der Beschreibung richtiggestellt.
ALTER TABLE workflow_definitions ADD COLUMN description TEXT NOT NULL DEFAULT '';

UPDATE workflow_definitions SET steps = COALESCE((
    SELECT jsonb_agg(jsonb_build_object(
        'name', left(COALESCE(NULLIF(btrim(step->>'name'), ''), 'Schritt ' || position), 200),
        'description', left(COALESCE(
            NULLIF(btrim(step->>'description'), ''),
            CASE step->>'assignee'
                WHEN 'system' THEN 'Wird nicht automatisch ausgeführt; bitte manuell erledigen.'
                WHEN 'manager' THEN 'Zuständig: Leitung'
                WHEN 'warehouse' THEN 'Zuständig: Lager'
                WHEN 'technician' THEN 'Zuständig: Technik'
            END, ''), 1000)
    ) ORDER BY position)
    FROM jsonb_array_elements(CASE WHEN jsonb_typeof(steps) = 'array' THEN steps ELSE '[]'::jsonb END)
        WITH ORDINALITY AS element(step, position)
), '[]'::jsonb);
UPDATE workflow_definitions SET is_active = TRUE WHERE is_active IS NULL;
ALTER TABLE workflow_definitions
    ALTER COLUMN steps SET NOT NULL,
    ALTER COLUMN is_active SET NOT NULL;

-- Ein gestarteter Ablauf behaelt seine Schritte, auch wenn die Definition spaeter
-- geaendert wird.
ALTER TABLE workflow_instances
    ADD COLUMN steps JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN reference_label VARCHAR(255) NOT NULL DEFAULT '',
    ADD COLUMN started_by_name VARCHAR(255) NOT NULL DEFAULT '',
    ADD COLUMN revision INTEGER NOT NULL DEFAULT 1;

UPDATE workflow_instances instance SET
    steps = definition.steps,
    current_step = LEAST(GREATEST(COALESCE(instance.current_step, 0), 0), jsonb_array_length(definition.steps)),
    status = CASE
        WHEN instance.status = 'approved' THEN 'completed'
        WHEN instance.status IN ('completed', 'rejected', 'cancelled') THEN instance.status
        ELSE 'active'
    END
FROM workflow_definitions definition WHERE definition.id = instance.definition_id;
ALTER TABLE workflow_instances
    ALTER COLUMN current_step SET NOT NULL,
    ALTER COLUMN status SET NOT NULL,
    ALTER COLUMN status SET DEFAULT 'active',
    ADD CONSTRAINT workflow_instances_status_check CHECK (status IN ('active', 'completed', 'rejected', 'cancelled'));

ALTER TABLE workflow_actions ADD COLUMN performed_by_name VARCHAR(255) NOT NULL DEFAULT '';

CREATE INDEX idx_workflow_instances_definition ON workflow_instances(tenant_id, definition_id);
