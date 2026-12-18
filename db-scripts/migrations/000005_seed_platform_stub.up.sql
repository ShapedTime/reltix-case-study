-- Synthetic data for the demo. The ids are fixed so that examples can refer to them.
INSERT INTO platform.managers (id, name) VALUES
  ('a0000000-0000-4000-8000-000000000001', 'Mia Keller'),
  ('a0000000-0000-4000-8000-000000000002', 'Jonas Brandt');

INSERT INTO platform.tenants (id, name, telegram_user_id) VALUES
  ('b0000000-0000-4000-8000-000000000001', 'Anna Schmidt', 1001),
  ('b0000000-0000-4000-8000-000000000002', 'Aghateymur Hasanzade', 830012693),
  ('b0000000-0000-4000-8000-000000000003', 'Clara Vogel', 1003);

INSERT INTO platform.manager_tenants (manager_id, tenant_id) VALUES
  ('a0000000-0000-4000-8000-000000000001', 'b0000000-0000-4000-8000-000000000001'),
  ('a0000000-0000-4000-8000-000000000001', 'b0000000-0000-4000-8000-000000000002'),
  ('a0000000-0000-4000-8000-000000000002', 'b0000000-0000-4000-8000-000000000003');
