ALTER TABLE inquiry.inquiries
  DROP CONSTRAINT inquiries_category_check,
  ADD CONSTRAINT inquiries_category_check CHECK (category IN ('repair', 'status', 'general_info'));

-- Only the seeded inquiry from 000006 is known to have had the category.
UPDATE inquiry.inquiries SET category = 'status' WHERE id = 'c0000000-0000-4000-8000-000000000007';
