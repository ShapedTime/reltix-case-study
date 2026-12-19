-- handled_by is who answers the tenant. The escalation reason only says why the
-- manager was called. resolved_at is kept when an inquiry is reopened, so that
-- repeat contact after it can be measured.
ALTER TABLE inquiry.inquiries
  ADD COLUMN handled_by  text NOT NULL DEFAULT 'bot' CHECK (handled_by IN ('bot', 'manager')),
  ADD COLUMN resolved_at timestamptz;

UPDATE inquiry.inquiries
SET resolved_at = last_message_at
WHERE status = 'resolved';

-- An emergency stays with the manager even when it is resolved. After a failure of
-- the bot, the manager only has the inquiry if they replied.
UPDATE inquiry.inquiries i
SET handled_by = 'manager'
WHERE escalation_reason IS NOT DISTINCT FROM 'emergency'
   OR (status <> 'resolved' AND escalation_reason IN ('bot_asked', 'tenant_asked'))
   OR (status <> 'resolved' AND EXISTS (
        SELECT 1 FROM inquiry.inquiry_messages m
        WHERE m.inquiry_id = i.id AND m.author = 'manager'));

-- The manager replied, but the bot went on answering. They should have a look.
UPDATE inquiry.inquiries
SET status = 'needs_manager'
WHERE handled_by = 'manager' AND status = 'bot_handling';
