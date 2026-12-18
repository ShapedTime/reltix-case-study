-- A status question is about an existing inquiry, so a new one can't have that
-- category. null now means that no category fits or that the LLM failed.
UPDATE inquiry.inquiries SET category = NULL WHERE category = 'status';

ALTER TABLE inquiry.inquiries
  DROP CONSTRAINT inquiries_category_check,
  ADD CONSTRAINT inquiries_category_check CHECK (category IN ('repair', 'general_info'));
