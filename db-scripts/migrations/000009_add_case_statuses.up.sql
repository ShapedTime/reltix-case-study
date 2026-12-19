-- A case can be closed, with or without a visit.
ALTER TABLE platform.maintenance_cases
  DROP CONSTRAINT maintenance_cases_status_check,
  ADD CONSTRAINT maintenance_cases_status_check CHECK (status IN ('open', 'scheduled', 'cancelled', 'done'));
