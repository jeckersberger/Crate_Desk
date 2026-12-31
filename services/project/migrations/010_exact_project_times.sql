-- Exact times are optional. Without one the calendar date counts as a whole day
-- (Europe/Berlin), exactly as before, so existing rows need no change. The dates
-- stay filled for everything that only works with days.
ALTER TABLE projects
    ADD COLUMN start_at TIMESTAMPTZ,
    ADD COLUMN end_at TIMESTAMPTZ,
    ADD COLUMN setup_at TIMESTAMPTZ,
    ADD COLUMN teardown_at TIMESTAMPTZ;

-- end is excluded; reservations stored before this version are whole days.
ALTER TABLE reservations
    ADD COLUMN starts_at TIMESTAMPTZ,
    ADD COLUMN ends_at TIMESTAMPTZ;
