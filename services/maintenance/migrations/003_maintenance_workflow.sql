-- Wartungsaufgaben: Kosten in Cent als BIGINT, Art, Checkliste, Abschlussangaben.
ALTER TABLE maintenance_tasks ALTER COLUMN cost TYPE BIGINT;
UPDATE maintenance_tasks SET cost = 0 WHERE cost IS NULL;
ALTER TABLE maintenance_tasks
    ALTER COLUMN cost SET NOT NULL,
    ADD COLUMN task_type VARCHAR(20) NOT NULL DEFAULT 'maintenance',
    ADD COLUMN checklist JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN completion_notes TEXT,
    ADD COLUMN started_at TIMESTAMPTZ,
    ADD COLUMN schedule_due_on DATE;

-- Die Werkstatt hat bisher alle Aufgaben ohne Wartungsplan als Reparatur gefuehrt.
UPDATE maintenance_tasks SET task_type = 'repair' WHERE schedule_id IS NULL;

-- Bisher wurde jeder Text als Status und Prioritaet angenommen.
UPDATE maintenance_tasks SET status = 'pending'
    WHERE status IS NULL OR status NOT IN ('pending', 'in_progress', 'completed', 'cancelled');
UPDATE maintenance_tasks SET priority = 'medium'
    WHERE priority IS NULL OR priority NOT IN ('low', 'medium', 'high', 'critical');
UPDATE maintenance_tasks SET completed_at = COALESCE(updated_at, created_at, NOW())
    WHERE status = 'completed' AND completed_at IS NULL;
UPDATE maintenance_tasks SET completed_at = NULL WHERE status <> 'completed';

ALTER TABLE maintenance_tasks
    ALTER COLUMN status SET NOT NULL,
    ALTER COLUMN priority SET NOT NULL,
    ALTER COLUMN priority SET DEFAULT 'medium',
    ADD CONSTRAINT maintenance_tasks_type_check CHECK (task_type IN ('maintenance', 'repair')),
    ADD CONSTRAINT maintenance_tasks_status_check CHECK (status IN ('pending', 'in_progress', 'completed', 'cancelled')),
    ADD CONSTRAINT maintenance_tasks_priority_check CHECK (priority IN ('low', 'medium', 'high', 'critical')),
    ADD CONSTRAINT maintenance_tasks_completed_check CHECK ((status = 'completed') = (completed_at IS NOT NULL));

-- Hoechstens eine offene, automatisch erzeugte Aufgabe je Wartungsplan, auch bei mehreren Dienst-Instanzen.
CREATE UNIQUE INDEX uq_maintenance_tasks_open_occurrence ON maintenance_tasks (schedule_id)
    WHERE schedule_due_on IS NOT NULL AND status IN ('pending', 'in_progress');
CREATE INDEX idx_maintenance_tasks_tenant_status ON maintenance_tasks (tenant_id, status, due_date);
CREATE INDEX idx_maintenance_tasks_schedule ON maintenance_tasks (schedule_id);

-- Wartungsplaene: Faelligkeit ist ein Kalendertag. Die Oberflaeche speicherte bisher lokale
-- Mitternacht als UTC-Zeitpunkt; die Umrechnung nach Berlin liefert den gewaehlten Tag zurueck.
ALTER TABLE maintenance_schedules
    ALTER COLUMN next_due_at TYPE DATE USING ((next_due_at AT TIME ZONE 'Europe/Berlin')::date),
    ADD COLUMN checklist JSONB NOT NULL DEFAULT '[]'::jsonb,
    ADD COLUMN updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();
UPDATE maintenance_schedules SET is_active = TRUE WHERE is_active IS NULL;
-- Ohne gueltiges Intervall darf kein Plan automatisch Aufgaben erzeugen.
UPDATE maintenance_schedules SET interval_days = 365, is_active = FALSE
    WHERE interval_days IS NULL OR interval_days < 1 OR interval_days > 3650;
ALTER TABLE maintenance_schedules
    ALTER COLUMN is_active SET NOT NULL,
    ALTER COLUMN interval_days SET NOT NULL,
    ADD CONSTRAINT maintenance_schedules_interval_check CHECK (interval_days BETWEEN 1 AND 3650);
CREATE INDEX idx_maintenance_schedules_due ON maintenance_schedules (next_due_at) WHERE is_active;

-- E-Check: Sicht-/Funktionspruefung, Pruefnorm und angewandter Schutzleiter-Grenzwert.
-- Bei Altbestaenden bleiben die Felder leer: Die Angaben wurden damals nicht gespeichert.
-- Fremde Werte gelten als unvollstaendig, nie als bestanden; der alte Wert bleibt in der Bemerkung lesbar.
UPDATE echeck_records SET notes = concat_ws(' ', NULLIF(notes, ''), '[Früheres Ergebnis: ' || result || ']'), result = 'pending'
    WHERE result NOT IN ('pending', 'passed', 'conditional', 'failed');
ALTER TABLE echeck_records
    ADD COLUMN visual_inspection_ok BOOLEAN,
    ADD COLUMN functional_test_ok BOOLEAN,
    ADD COLUMN test_standard TEXT,
    ADD COLUMN protection_conductor_limit DECIMAL(10,4),
    ADD COLUMN limit_reason TEXT,
    ADD COLUMN created_by UUID,
    ADD CONSTRAINT echeck_records_result_check CHECK (result IN ('pending', 'passed', 'conditional', 'failed')),
    ADD CONSTRAINT echeck_records_safety_check CHECK (
        result <> 'passed' OR (visual_inspection_ok IS NOT FALSE AND functional_test_ok IS NOT FALSE)
    );
CREATE INDEX idx_echeck_latest ON echeck_records (tenant_id, equipment_id, check_date DESC, created_at DESC);
