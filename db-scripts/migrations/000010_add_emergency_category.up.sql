-- For a new inquiry that is an emergency. It is always escalated too.
ALTER TABLE inquiry.inquiries
  DROP CONSTRAINT inquiries_category_check,
  ADD CONSTRAINT inquiries_category_check CHECK (category IN ('repair', 'general_info', 'emergency'));
