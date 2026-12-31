-- Ganze Tage beginnen und enden ab jetzt um Mitternacht in Europe/Berlin statt in UTC,
-- damit sie neben Zeiträumen mit Uhrzeit richtig liegen. Umgestellt wird nur, was genau
-- auf UTC-Mitternacht liegt, also bisher als ganzer Tag gespeichert wurde; der
-- Kalendertag bleibt derselbe. Echte Uhrzeiten (etwa der Beginn einer vorzeitigen
-- Ausgabe) bleiben unverändert. Läge ein Ende dadurch vor einem solchen Beginn, bleibt
-- es, wo es war.
UPDATE rental_requirements r
SET starts_at = day.starts, ends_at = CASE WHEN day.ends > day.starts THEN day.ends ELSE r.ends_at END
FROM (
    SELECT tenant_id, id,
        CASE WHEN date_trunc('day', starts_at AT TIME ZONE 'UTC') = starts_at AT TIME ZONE 'UTC'
            THEN (starts_at AT TIME ZONE 'UTC') AT TIME ZONE 'Europe/Berlin' ELSE starts_at END AS starts,
        CASE WHEN date_trunc('day', ends_at AT TIME ZONE 'UTC') = ends_at AT TIME ZONE 'UTC'
            THEN (ends_at AT TIME ZONE 'UTC') AT TIME ZONE 'Europe/Berlin' ELSE ends_at END AS ends
    FROM rental_requirements
) day
WHERE day.tenant_id = r.tenant_id AND day.id = r.id AND (day.starts <> r.starts_at OR day.ends <> r.ends_at);

UPDATE rental_allocations a
SET starts_at = day.starts, ends_at = CASE WHEN day.starts IS NULL OR day.ends > day.starts THEN day.ends ELSE a.ends_at END
FROM (
    SELECT id,
        CASE WHEN date_trunc('day', starts_at AT TIME ZONE 'UTC') = starts_at AT TIME ZONE 'UTC'
            THEN (starts_at AT TIME ZONE 'UTC') AT TIME ZONE 'Europe/Berlin' ELSE starts_at END AS starts,
        CASE WHEN date_trunc('day', ends_at AT TIME ZONE 'UTC') = ends_at AT TIME ZONE 'UTC'
            THEN (ends_at AT TIME ZONE 'UTC') AT TIME ZONE 'Europe/Berlin' ELSE ends_at END AS ends
    FROM rental_allocations
) day
WHERE day.id = a.id AND (day.starts <> a.starts_at OR day.ends <> a.ends_at);

-- Wie die Firma Miettage zählt: Kalendertage (wie bisher) oder angefangene 24 Stunden.
ALTER TABLE price_settings ADD COLUMN billing_day TEXT NOT NULL DEFAULT 'calendar' CHECK (billing_day IN ('calendar','hours24'));
