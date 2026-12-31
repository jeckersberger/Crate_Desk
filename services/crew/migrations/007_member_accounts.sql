-- Verknüpfung eines Crew-Mitglieds mit einem Benutzerkonto des Auth-Dienstes.
-- Sie wird nur von Administratoren gesetzt und nie aus der E-Mail-Adresse abgeleitet.
ALTER TABLE crew_members ADD COLUMN IF NOT EXISTS user_id UUID;

CREATE UNIQUE INDEX IF NOT EXISTS idx_crew_members_tenant_user
    ON crew_members(tenant_id, user_id) WHERE user_id IS NOT NULL;

-- Protokoll jeder Änderung. Ohne Fremdschlüssel, damit es das Crew-Mitglied überdauert.
CREATE TABLE IF NOT EXISTS crew_member_account_events (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    tenant_id UUID NOT NULL,
    crew_member_id UUID NOT NULL,
    old_user_id UUID,
    new_user_id UUID,
    actor_id UUID NOT NULL,
    actor_email TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT crew_member_account_events_change_check CHECK (old_user_id IS DISTINCT FROM new_user_id)
);
CREATE INDEX IF NOT EXISTS idx_crew_member_account_events_member
    ON crew_member_account_events(tenant_id, crew_member_id, id DESC);

CREATE FUNCTION reject_crew_account_event_mutation() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'crew account log is immutable'; END;
$$;
CREATE TRIGGER crew_member_account_events_immutable BEFORE UPDATE OR DELETE ON crew_member_account_events
    FOR EACH ROW EXECUTE FUNCTION reject_crew_account_event_mutation();
