UPDATE platform.maintenance_cases
SET status = CASE WHEN scheduled_for IS NULL THEN 'open' ELSE 'scheduled' END
WHERE status IN ('cancelled', 'done');

ALTER TABLE platform.maintenance_cases
  DROP CONSTRAINT maintenance_cases_status_check,
  ADD CONSTRAINT maintenance_cases_status_check CHECK (status IN ('open', 'scheduled'));
