-- Superusers bypass row-level security, so the server switches to this role when it connects.
CREATE ROLE reltix_app NOLOGIN;

GRANT USAGE ON SCHEMA inquiry, platform TO reltix_app;
GRANT USAGE ON SEQUENCE inquiry.reference_seq TO reltix_app;
GRANT SELECT, INSERT, UPDATE ON inquiry.inquiries TO reltix_app;
GRANT SELECT, INSERT ON inquiry.inquiry_messages TO reltix_app;
GRANT SELECT ON platform.tenants, platform.managers, platform.manager_tenants TO reltix_app;
GRANT SELECT, INSERT, UPDATE ON platform.maintenance_cases TO reltix_app;

ALTER TABLE inquiry.inquiries ENABLE ROW LEVEL SECURITY;
ALTER TABLE inquiry.inquiries FORCE ROW LEVEL SECURITY;
ALTER TABLE inquiry.inquiry_messages ENABLE ROW LEVEL SECURITY;
ALTER TABLE inquiry.inquiry_messages FORCE ROW LEVEL SECURITY;

-- The policies also check writes. With neither setting present, no rows match.
CREATE POLICY tenant_own ON inquiry.inquiries
  USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE POLICY manager_portfolio ON inquiry.inquiries
  USING (EXISTS (
    SELECT 1 FROM platform.manager_tenants mt
    WHERE mt.tenant_id = inquiries.tenant_id
      AND mt.manager_id = NULLIF(current_setting('app.manager_id', true), '')::uuid));

CREATE POLICY tenant_own ON inquiry.inquiry_messages
  USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE POLICY manager_portfolio ON inquiry.inquiry_messages
  USING (EXISTS (
    SELECT 1 FROM platform.manager_tenants mt
    WHERE mt.tenant_id = inquiry_messages.tenant_id
      AND mt.manager_id = NULLIF(current_setting('app.manager_id', true), '')::uuid));
