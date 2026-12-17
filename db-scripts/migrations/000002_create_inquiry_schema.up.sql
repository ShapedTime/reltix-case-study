CREATE SCHEMA inquiry;

CREATE SEQUENCE inquiry.reference_seq START 1000;

-- tenant_id and maintenance_case_id have no foreign keys: platform stands in for an external system.
CREATE TABLE inquiry.inquiries (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  reference           text NOT NULL UNIQUE
                        DEFAULT 'R-' || to_char(now(), 'YY') || '-' || nextval('inquiry.reference_seq'),
  tenant_id           uuid NOT NULL,
  -- null when the LLM failed before categorizing
  category            text CHECK (category IN ('repair', 'status', 'general_info')),
  status              text NOT NULL DEFAULT 'bot_handling'
                        CHECK (status IN ('bot_handling', 'needs_manager', 'waiting_on_tenant', 'resolved')),
  maintenance_case_id uuid,
  escalation_reason   text CHECK (escalation_reason IN ('bot_asked', 'llm_unavailable', 'emergency', 'tenant_asked')),
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  last_message_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (id, tenant_id) -- target of the inquiry_messages foreign key
);

CREATE TABLE inquiry.inquiry_messages (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  inquiry_id         uuid NOT NULL,
  tenant_id          uuid NOT NULL,
  direction          text NOT NULL CHECK (direction IN ('in', 'out')),
  author             text NOT NULL CHECK (author IN ('tenant', 'bot', 'manager', 'system')),
  body               text NOT NULL,
  channel_message_id text UNIQUE, -- idempotency key, inbound only
  -- not now(): messages saved in one transaction must keep their order
  created_at         timestamptz NOT NULL DEFAULT clock_timestamp(),
  -- a message can't belong to a different tenant than its inquiry
  FOREIGN KEY (inquiry_id, tenant_id) REFERENCES inquiry.inquiries (id, tenant_id),
  CHECK ((direction = 'in') = (author = 'tenant'))
);

CREATE INDEX ON inquiry.inquiry_messages (tenant_id, created_at);  -- a tenant's recent history
CREATE INDEX ON inquiry.inquiry_messages (inquiry_id, created_at); -- one inquiry's thread
