-- The bot had a reply, but it could not be sent to the tenant.
ALTER TABLE inquiry.inquiries
  DROP CONSTRAINT inquiries_escalation_reason_check,
  ADD CONSTRAINT inquiries_escalation_reason_check
    CHECK (escalation_reason IN ('bot_asked', 'llm_unavailable', 'reply_unavailable', 'emergency', 'tenant_asked'));
