# Engineering notes

I built one slice of [my Part 1 plan](Tenant%20self-service%20notes.md): a tenant reports a repair in a chat and asks for its status, and the manager works the inquiry in a web inbox. I chose it because it runs through the whole system, from the chat to the manager and back.

## Key decisions

- **The LLM never decides access.** Only the gateway decides who the tenant is, and tools take no ids. Every query for inquiries or cases filters by tenant or manager, and row-level security backs that up for inquiries.
- **Clear emergencies don't wait for the LLM.** A message with a keyword like "smell gas" skips the queue and all agents: the tenant gets fixed safety advice and the manager the inquiry. The categorizer catches other wordings.
- **Only one side answers at a time.** The manager takes over from the bot by replying. Resolving the inquiry hands it back to the bot, except for emergencies.
- **Failures go to a person.** If the LLM, a tool or sending a reply fails, the manager gets the inquiry and the tenant a holding reply.
- **Two kinds of tests.** Scripted agents test the flow and its failures. About 200 live cases test the prompts on the real model, a third of them held out to check that prompt fixes work in general. I also tested all flows by hand through the Telegram bot. One bug found by hand is now a live test: after a vague start like "I have an issue", each message opened a new inquiry.

## Deviations from Part 1

- **Simplified, as planned for the slice:** Telegram polling instead of WhatsApp and email, one binary instead of services, an in-memory queue instead of PGMQ with an outbox, and no verifier agent.
- **Changed while building:** no "status" category, because those questions belong to an existing inquiry. The agent reads the case status through a tool, not from the prompt, so it is always current.
- **Added:** an `emergency` category, closing cases and inquiries, and fixed messages about visits instead of LLM text.
- **Left out:** photos, draft mode, merging or moving inquiries, and general answers for unknown senders.

## Known limitations

- Managers get no alerts, so an emergency waits until someone looks at the inbox.
- Queued messages are lost if the server stops, and one that Telegram delivers twice is handled twice.
- The bot is told to answer in the tenant's language, but emergency keywords, fixed replies and live cases are English only.
- The 30% goal can't be measured yet. I store when an inquiry was resolved, but not when it was escalated or what each agent run cost.
- Live tests run only on request, use made-up messages and can fail by chance. The frontend has no tests.
- Manager login is simulated: a caller can claim to be any manager.

## What I would do next

1. Alert managers, starting with emergencies.
2. Add WhatsApp and email, the channels of the initial release.
3. Add a durable queue, an outbox and deduplication, so that messages aren't lost or handled twice.
4. Add a real login and draft mode for a pilot.
5. Store metrics and agent runs, to measure the 30% goal and the cost per inquiry.
