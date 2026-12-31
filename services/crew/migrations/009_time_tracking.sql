-- Zeiterfassung: Tätigkeit, laufende Pausen, höchstens ein laufender Timer je Person
-- und ein unveränderliches Protokoll aller Änderungen.
ALTER TABLE time_entries
    ADD COLUMN IF NOT EXISTS activity VARCHAR(100),
    ADD COLUMN IF NOT EXISTS break_seconds INTEGER NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS break_started_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

UPDATE time_entries SET break_minutes = COALESCE(break_minutes, 0), status = COALESCE(status, 'active')
WHERE break_minutes IS NULL OR status IS NULL;
UPDATE time_entries SET break_seconds = break_minutes * 60 WHERE break_minutes > 0;

-- Bisher stand die Tätigkeit vor der Notiz ("Aufbau: Bühne links").
UPDATE time_entries e SET activity = known.name, notes = NULLIF(substr(e.notes, length(known.name) + 3), '')
FROM (VALUES ('Lagerarbeit'), ('Aufbau'), ('Abbau'), ('Transport'), ('Planung'),
             ('Licht-Programmierung'), ('Ton-Check'), ('Vorbereitung')) AS known(name)
WHERE e.notes = known.name OR e.notes LIKE known.name || ': %';

-- Ohne Fremdschlüssel, damit das Protokoll jeden Eintrag überdauert.
CREATE TABLE IF NOT EXISTS time_entry_events (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id UUID NOT NULL,
    time_entry_id UUID NOT NULL,
    action VARCHAR(20) NOT NULL
        CHECK (action IN ('started', 'break_started', 'break_ended', 'stopped', 'added', 'corrected', 'cancelled')),
    reason TEXT NOT NULL DEFAULT '',
    old_values JSONB,
    new_values JSONB NOT NULL,
    actor_id UUID,
    actor_email TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS idx_time_entry_events_entry ON time_entry_events(tenant_id, time_entry_id, id DESC);

CREATE FUNCTION reject_time_entry_event_mutation() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'time entry log is immutable'; END;
$$;
CREATE TRIGGER time_entry_events_immutable BEFORE UPDATE OR DELETE ON time_entry_events
    FOR EACH ROW EXECUTE FUNCTION reject_time_entry_event_mutation();

-- Doppelt gestartete Timer: Der früheste bleibt, die übrigen werden storniert statt gelöscht.
WITH ranked AS (
    SELECT id, row_number() OVER (PARTITION BY tenant_id, crew_member_id ORDER BY check_in_time, created_at, id) AS position
    FROM time_entries WHERE status = 'active'
), cancelled AS (
    UPDATE time_entries e SET status = 'cancelled', updated_at = NOW()
    FROM ranked WHERE ranked.id = e.id AND ranked.position > 1
    RETURNING e.*
)
INSERT INTO time_entry_events (tenant_id, time_entry_id, action, reason, old_values, new_values, actor_email)
SELECT tenant_id, id, 'cancelled', 'Doppelt gestarteter Timer bei der Umstellung', data || '{"status":"active"}', data || '{"status":"cancelled"}', 'System'
FROM (
    SELECT tenant_id, id, jsonb_build_object('assignment_id', assignment_id, 'project_id', project_id, 'activity', COALESCE(activity, ''),
        'check_in_time', check_in_time, 'check_out_time', check_out_time, 'break_minutes', break_minutes, 'notes', COALESCE(notes, '')) AS data
    FROM cancelled
) snapshot;

ALTER TABLE time_entries ADD CONSTRAINT time_entries_status_check
    CHECK (status IN ('active', 'completed', 'cancelled')) NOT VALID;
CREATE UNIQUE INDEX IF NOT EXISTS idx_time_entries_one_active
    ON time_entries(tenant_id, crew_member_id) WHERE status = 'active';
CREATE INDEX IF NOT EXISTS idx_time_entries_tenant_start ON time_entries(tenant_id, check_in_time);
