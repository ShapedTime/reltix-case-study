-- Synthetic inquiries for the demo, on top of the managers and tenants from 000005.
-- Times are relative to when this runs, so a fresh setup looks recent. References
-- stay below 1000, where inquiry.reference_seq starts.
INSERT INTO platform.tenants (id, name, telegram_user_id) VALUES
  ('b0000000-0000-4000-8000-000000000004', 'Lukas Weber', 1004),
  ('b0000000-0000-4000-8000-000000000005', 'Sofia Rossi', 1005),
  ('b0000000-0000-4000-8000-000000000006', 'Jakub Nowak', 1006),
  ('b0000000-0000-4000-8000-000000000007', 'Hannah Fischer', 1007);

INSERT INTO platform.manager_tenants (manager_id, tenant_id) VALUES
  ('a0000000-0000-4000-8000-000000000001', 'b0000000-0000-4000-8000-000000000004'),
  ('a0000000-0000-4000-8000-000000000001', 'b0000000-0000-4000-8000-000000000005'),
  ('a0000000-0000-4000-8000-000000000002', 'b0000000-0000-4000-8000-000000000006'),
  ('a0000000-0000-4000-8000-000000000002', 'b0000000-0000-4000-8000-000000000007');

INSERT INTO platform.maintenance_cases (id, tenant_id, description, status, scheduled_for) VALUES
  ('e0000000-0000-4000-8000-000000000001', 'b0000000-0000-4000-8000-000000000006',
   'Bathroom ceiling light does not turn on, also not with a new bulb.', 'scheduled', current_date - 12),
  ('e0000000-0000-4000-8000-000000000002', 'b0000000-0000-4000-8000-000000000004',
   'Bedroom radiator stays cold at full setting. Other radiators work.', 'scheduled', current_date + 1),
  ('e0000000-0000-4000-8000-000000000003', 'b0000000-0000-4000-8000-000000000002',
   'Bathroom extractor fan rattles loudly and barely draws air.', 'open', NULL);

INSERT INTO inquiry.inquiries (id, reference, tenant_id, category, status, maintenance_case_id, escalation_reason) VALUES
  -- Jakub Nowak: bathroom light, repaired
  ('c0000000-0000-4000-8000-000000000001', 'R-26-0901', 'b0000000-0000-4000-8000-000000000006',
   'repair', 'resolved', 'e0000000-0000-4000-8000-000000000001', NULL),
  -- Hannah Fischer: bulky waste, answered by the bot
  ('c0000000-0000-4000-8000-000000000002', 'R-26-0902', 'b0000000-0000-4000-8000-000000000007',
   'general_info', 'resolved', NULL, NULL),
  -- Anna Schmidt: quiet hours, answered by the bot
  ('c0000000-0000-4000-8000-000000000003', 'R-26-0903', 'b0000000-0000-4000-8000-000000000001',
   'general_info', 'resolved', NULL, NULL),
  -- Sofia Rossi: intercom, asked for a person
  ('c0000000-0000-4000-8000-000000000004', 'R-26-0904', 'b0000000-0000-4000-8000-000000000005',
   'repair', 'waiting_on_tenant', NULL, 'tenant_asked'),
  -- Lukas Weber: cold radiator, visit scheduled
  ('c0000000-0000-4000-8000-000000000005', 'R-26-0905', 'b0000000-0000-4000-8000-000000000004',
   'repair', 'bot_handling', 'e0000000-0000-4000-8000-000000000002', NULL),
  -- Aghateymur Hasanzade: extractor fan, visit not scheduled yet
  ('c0000000-0000-4000-8000-000000000006', 'R-26-0906', 'b0000000-0000-4000-8000-000000000002',
   'repair', 'bot_handling', 'e0000000-0000-4000-8000-000000000003', NULL),
  -- Clara Vogel: asks about a repair the bot can't find
  ('c0000000-0000-4000-8000-000000000007', 'R-26-0907', 'b0000000-0000-4000-8000-000000000003',
   'status', 'needs_manager', NULL, 'bot_asked'),
  -- Sofia Rossi: the LLM failed, so there is no category
  ('c0000000-0000-4000-8000-000000000008', 'R-26-0908', 'b0000000-0000-4000-8000-000000000005',
   NULL, 'needs_manager', NULL, 'llm_unavailable'),
  -- Jakub Nowak: water through the ceiling
  ('c0000000-0000-4000-8000-000000000009', 'R-26-0909', 'b0000000-0000-4000-8000-000000000006',
   'repair', 'needs_manager', NULL, 'emergency');

INSERT INTO inquiry.inquiry_messages (inquiry_id, tenant_id, direction, author, body, created_at) VALUES
  -- Jakub Nowak: bathroom light
  ('c0000000-0000-4000-8000-000000000001', 'b0000000-0000-4000-8000-000000000006', 'in', 'tenant',
   'Hello, the ceiling light in my bathroom stopped working.',
   now() - interval '16 days'),
  ('c0000000-0000-4000-8000-000000000001', 'b0000000-0000-4000-8000-000000000006', 'out', 'bot',
   'Sorry to hear that. Since when has it been off, and have you already tried a new bulb?',
   now() - interval '16 days' + interval '1 minute'),
  ('c0000000-0000-4000-8000-000000000001', 'b0000000-0000-4000-8000-000000000006', 'in', 'tenant',
   'Since yesterday. I put in a new bulb but it still doesn''t turn on.',
   now() - interval '16 days' + interval '9 minutes'),
  ('c0000000-0000-4000-8000-000000000001', 'b0000000-0000-4000-8000-000000000006', 'out', 'bot',
   'Thanks, I''ve opened a maintenance case for the bathroom light. Your reference is R-26-0901. Your property manager will arrange a visit.',
   now() - interval '16 days' + interval '10 minutes'),
  ('c0000000-0000-4000-8000-000000000001', 'b0000000-0000-4000-8000-000000000006', 'out', 'manager',
   'Hi Jakub, an electrician will come by on ' || to_char(current_date - 12, 'FMDD FMMonth') || ' in the morning.',
   now() - interval '15 days'),
  ('c0000000-0000-4000-8000-000000000001', 'b0000000-0000-4000-8000-000000000006', 'in', 'tenant',
   'The light works again, thank you!',
   now() - interval '11 days'),

  -- Hannah Fischer: bulky waste
  ('c0000000-0000-4000-8000-000000000002', 'b0000000-0000-4000-8000-000000000007', 'in', 'tenant',
   'Hi, I have an old sofa to get rid of. Can I leave it next to the bins?',
   now() - interval '9 days'),
  ('c0000000-0000-4000-8000-000000000002', 'b0000000-0000-4000-8000-000000000007', 'out', 'bot',
   'Please don''t leave it next to the bins. You can book a bulky waste pickup with the city and put the sofa outside on the evening before.',
   now() - interval '9 days' + interval '1 minute'),
  ('c0000000-0000-4000-8000-000000000002', 'b0000000-0000-4000-8000-000000000007', 'in', 'tenant',
   'Good to know, I''ll book one.',
   now() - interval '9 days' + interval '6 minutes'),

  -- Anna Schmidt: quiet hours
  ('c0000000-0000-4000-8000-000000000003', 'b0000000-0000-4000-8000-000000000001', 'in', 'tenant',
   'Hi, what are the quiet hours in our building?',
   now() - interval '6 days'),
  ('c0000000-0000-4000-8000-000000000003', 'b0000000-0000-4000-8000-000000000001', 'out', 'bot',
   'Quiet hours are from 22:00 to 6:00, and all day on Sundays and public holidays.',
   now() - interval '6 days' + interval '1 minute'),
  ('c0000000-0000-4000-8000-000000000003', 'b0000000-0000-4000-8000-000000000001', 'in', 'tenant',
   'Great, thanks!',
   now() - interval '6 days' + interval '3 minutes'),

  -- Sofia Rossi: intercom
  ('c0000000-0000-4000-8000-000000000004', 'b0000000-0000-4000-8000-000000000005', 'in', 'tenant',
   'The intercom button no longer opens the front door.',
   now() - interval '4 days'),
  ('c0000000-0000-4000-8000-000000000004', 'b0000000-0000-4000-8000-000000000005', 'out', 'bot',
   'Sorry about that. Since when has it stopped working, and can you still hear people who ring?',
   now() - interval '4 days' + interval '1 minute'),
  ('c0000000-0000-4000-8000-000000000004', 'b0000000-0000-4000-8000-000000000005', 'in', 'tenant',
   'I''d rather talk to a person about this, please.',
   now() - interval '4 days' + interval '5 minutes'),
  ('c0000000-0000-4000-8000-000000000004', 'b0000000-0000-4000-8000-000000000005', 'out', 'bot',
   'Of course. I''ve asked your property manager to take over. They will reply here.',
   now() - interval '4 days' + interval '6 minutes'),
  ('c0000000-0000-4000-8000-000000000004', 'b0000000-0000-4000-8000-000000000005', 'out', 'manager',
   'Hi Sofia, this is Mia Keller. I can send a technician to look at the intercom. Which mornings would suit you?',
   now() - interval '2 days'),

  -- Lukas Weber: cold radiator
  ('c0000000-0000-4000-8000-000000000005', 'b0000000-0000-4000-8000-000000000004', 'in', 'tenant',
   'Hi, the radiator in my bedroom stays cold even when I turn it all the way up.',
   now() - interval '3 days'),
  ('c0000000-0000-4000-8000-000000000005', 'b0000000-0000-4000-8000-000000000004', 'out', 'bot',
   'Sorry to hear that. Since when has it been cold, and do your other radiators work? A photo of the valve would help if you have one.',
   now() - interval '3 days' + interval '1 minute'),
  ('c0000000-0000-4000-8000-000000000005', 'b0000000-0000-4000-8000-000000000004', 'in', 'tenant',
   'For two days now. The ones in the kitchen and living room are fine.',
   now() - interval '3 days' + interval '12 minutes'),
  ('c0000000-0000-4000-8000-000000000005', 'b0000000-0000-4000-8000-000000000004', 'out', 'bot',
   'Thanks, I''ve opened a maintenance case for the bedroom radiator. Your reference is R-26-0905. Your property manager will arrange a visit.',
   now() - interval '3 days' + interval '13 minutes'),
  ('c0000000-0000-4000-8000-000000000005', 'b0000000-0000-4000-8000-000000000004', 'in', 'tenant',
   'When is someone coming for the radiator?',
   now() - interval '4 hours'),
  ('c0000000-0000-4000-8000-000000000005', 'b0000000-0000-4000-8000-000000000004', 'out', 'bot',
   'The repair visit for your bedroom radiator is scheduled for ' || to_char(current_date + 1, 'FMDD FMMonth') || '.',
   now() - interval '4 hours' + interval '1 minute'),

  -- Aghateymur Hasanzade: extractor fan
  ('c0000000-0000-4000-8000-000000000006', 'b0000000-0000-4000-8000-000000000002', 'in', 'tenant',
   'The fan in my bathroom has become really loud.',
   now() - interval '1 day'),
  ('c0000000-0000-4000-8000-000000000006', 'b0000000-0000-4000-8000-000000000002', 'out', 'bot',
   'Thanks for letting us know. Since when has it been loud, and does it still draw air?',
   now() - interval '1 day' + interval '1 minute'),
  ('c0000000-0000-4000-8000-000000000006', 'b0000000-0000-4000-8000-000000000002', 'in', 'tenant',
   'About a week. It rattles and the mirror stays foggy for an hour after a shower.',
   now() - interval '1 day' + interval '20 minutes'),
  ('c0000000-0000-4000-8000-000000000006', 'b0000000-0000-4000-8000-000000000002', 'out', 'bot',
   'Thanks, I''ve opened a maintenance case for the bathroom fan. Your reference is R-26-0906. Your property manager will arrange a visit.',
   now() - interval '1 day' + interval '21 minutes'),

  -- Clara Vogel: repair the bot can't find
  ('c0000000-0000-4000-8000-000000000007', 'b0000000-0000-4000-8000-000000000003', 'in', 'tenant',
   'When is someone coming to fix my balcony door? I called about it last week.',
   now() - interval '5 hours'),
  ('c0000000-0000-4000-8000-000000000007', 'b0000000-0000-4000-8000-000000000003', 'out', 'bot',
   'I can''t find a repair for your balcony door, so I''ve asked your property manager to check. They will reply here.',
   now() - interval '5 hours' + interval '1 minute'),

  -- Sofia Rossi: LLM failure, holding reply only
  ('c0000000-0000-4000-8000-000000000008', 'b0000000-0000-4000-8000-000000000005', 'in', 'tenant',
   'Hi, can I get a second key for the cellar?',
   now() - interval '2 hours'),
  ('c0000000-0000-4000-8000-000000000008', 'b0000000-0000-4000-8000-000000000005', 'out', 'system',
   'Thanks for your message. Your property manager will get back to you shortly.',
   now() - interval '2 hours' + interval '1 minute'),

  -- Jakub Nowak: water through the ceiling
  ('c0000000-0000-4000-8000-000000000009', 'b0000000-0000-4000-8000-000000000006', 'in', 'tenant',
   'Water is coming through my bathroom ceiling and it''s getting worse!',
   now() - interval '25 minutes'),
  ('c0000000-0000-4000-8000-000000000009', 'b0000000-0000-4000-8000-000000000006', 'out', 'bot',
   'This sounds urgent, so I''ve alerted your property manager. Please stay out of the bathroom and, if you can do it safely, switch off its electricity. If anyone is in danger, call 112.',
   now() - interval '24 minutes'),
  ('c0000000-0000-4000-8000-000000000009', 'b0000000-0000-4000-8000-000000000006', 'in', 'tenant',
   'OK, the power is off. Please hurry.',
   now() - interval '20 minutes');

-- Take the inquiry times from the messages, so the two can't disagree.
UPDATE inquiry.inquiries i
SET created_at = m.first_at, updated_at = m.last_at, last_message_at = m.last_at
FROM (
  SELECT inquiry_id, min(created_at) AS first_at, max(created_at) AS last_at
  FROM inquiry.inquiry_messages
  GROUP BY inquiry_id
) m
WHERE m.inquiry_id = i.id
  AND i.id IN (
    'c0000000-0000-4000-8000-000000000001',
    'c0000000-0000-4000-8000-000000000002',
    'c0000000-0000-4000-8000-000000000003',
    'c0000000-0000-4000-8000-000000000004',
    'c0000000-0000-4000-8000-000000000005',
    'c0000000-0000-4000-8000-000000000006',
    'c0000000-0000-4000-8000-000000000007',
    'c0000000-0000-4000-8000-000000000008',
    'c0000000-0000-4000-8000-000000000009');
