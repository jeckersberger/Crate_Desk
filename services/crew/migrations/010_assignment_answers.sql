-- Antwort eines Crew-Mitglieds, das seinen Einsatz angemeldet annimmt oder ablehnt.
ALTER TABLE crew_assignments
    ADD COLUMN IF NOT EXISTS responded_at TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS responded_by UUID,
    ADD COLUMN IF NOT EXISTS response_message TEXT;

-- Abgelaufene und zurückgezogene Anfragen blockieren keine neue Anfrage mehr.
ALTER TABLE crew_booking_requests DROP CONSTRAINT IF EXISTS crew_booking_requests_status_check;
ALTER TABLE crew_booking_requests ADD CONSTRAINT crew_booking_requests_status_check
    CHECK (status IN ('pending', 'accepted', 'declined', 'alternative', 'expired', 'withdrawn'));
