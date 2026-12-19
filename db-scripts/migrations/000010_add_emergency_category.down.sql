-- These inquiries keep their escalation reason, which also says emergency.
UPDATE inquiry.inquiries SET category = NULL WHERE category = 'emergency';

ALTER TABLE inquiry.inquiries
  DROP CONSTRAINT inquiries_category_check,
  ADD CONSTRAINT inquiries_category_check CHECK (category IN ('repair', 'general_info'));
