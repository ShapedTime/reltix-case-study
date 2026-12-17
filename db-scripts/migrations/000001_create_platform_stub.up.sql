-- Stub of the existing platform: only the columns this demo reads or writes.
CREATE SCHEMA platform;

CREATE TABLE platform.tenants (
  id               uuid PRIMARY KEY,
  name             text NOT NULL,
  telegram_user_id bigint NOT NULL UNIQUE
);

CREATE TABLE platform.managers (
  id   uuid PRIMARY KEY,
  name text NOT NULL
);

CREATE TABLE platform.manager_tenants (
  manager_id uuid NOT NULL REFERENCES platform.managers (id),
  tenant_id  uuid NOT NULL REFERENCES platform.tenants (id),
  PRIMARY KEY (manager_id, tenant_id)
);

CREATE TABLE platform.maintenance_cases (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES platform.tenants (id),
  description   text NOT NULL,
  status        text NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'scheduled')),
  scheduled_for date
);
