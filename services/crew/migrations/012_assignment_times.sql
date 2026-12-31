-- Einsätze mit genauer Uhrzeit und Ort. Ohne Uhrzeit gelten weiter ganze Tage.
ALTER TABLE crew_assignments
    ADD COLUMN starts_at TIMESTAMPTZ,
    ADD COLUMN ends_at TIMESTAMPTZ,
    ADD COLUMN place VARCHAR(300),
    ADD CONSTRAINT crew_assignments_times CHECK ((starts_at IS NULL) = (ends_at IS NULL) AND ends_at > starts_at);
