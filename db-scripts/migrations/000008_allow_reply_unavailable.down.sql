UPDATE inquiry.inquiries SET escalation_reason = 'llm_unavailable' WHERE escalation_reason = 'reply_unavailable';

ALTER TABLE inquiry.inquiries
  DROP CONSTRAINT inquiries_escalation_reason_check,
  ADD CONSTRAINT inquiries_escalation_reason_check
    CHECK (escalation_reason IN ('bot_asked', 'llm_unavailable', 'emergency', 'tenant_asked'));
