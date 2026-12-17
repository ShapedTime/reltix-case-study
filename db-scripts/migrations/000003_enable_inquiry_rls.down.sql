DROP POLICY manager_portfolio ON inquiry.inquiry_messages;
DROP POLICY tenant_own ON inquiry.inquiry_messages;
DROP POLICY manager_portfolio ON inquiry.inquiries;
DROP POLICY tenant_own ON inquiry.inquiries;

ALTER TABLE inquiry.inquiry_messages NO FORCE ROW LEVEL SECURITY;
ALTER TABLE inquiry.inquiry_messages DISABLE ROW LEVEL SECURITY;
ALTER TABLE inquiry.inquiries NO FORCE ROW LEVEL SECURITY;
ALTER TABLE inquiry.inquiries DISABLE ROW LEVEL SECURITY;

DROP OWNED BY reltix_app; -- revokes its grants
DROP ROLE reltix_app;
