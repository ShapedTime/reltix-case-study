# CLAUDE.md

Demo slice for a take-home challenge. `README.md` has the overview, setup, commands and configuration; keep it short and update it when any of those change.

Stack: Go with pgx and koanf (config), PostgreSQL, Vite + React (TypeScript, Tailwind). Ask before adding any other dependency or framework, backend or frontend.

## Scope

The spec is the "Part 2 slice" section of `docs/Tenant self-service notes.md` (flow, boundaries, acceptance criteria). Table and endpoint shapes are in its "Technical Plan" section.

Everything else in that file, and `docs/system design diagram (Claude draft).md`, describes the full product. Deliberately not built here: queues/outbox (PGMQ), tool-engine as a service (the orchestrator has an in-process `ToolEngine`), verifier agent, webhooks, separate services, HTTP between services.

## Principles

SOLID and DRY, but KISS and YAGNI win when they conflict. This is a demo:

- Interfaces only where packages meet, so tests can script a misbehaving agent or a failing LLM. None for a single implementation inside a package.
- No config options or abstractions for needs the slice doesn't have.
- Readability over premature optimization.
- SQL: readability always beats DRY. Write each query out in full where it runs, never built from shared pieces (column lists, filters, query endings), so it reads without assembling a string in your head. Repeating a query is fine.
- Other code: DRY usually wins, unless it hurts readability noticeably.

## Architecture

One Go binary. `cmd/server` wires the `internal/` packages that call each other through interfaces:

- `gateway`: polls Telegram, resolves the sender to a tenant via the tenant-records stub, sends replies.
- `orchestrator`: runs the flow below. The only caller of the agents. Its `ToolEngine` defines and runs the process agent's tools.
- `agent`: LLM calls (historic, categorizer, process). The process agent is the "main agent" of the docs. Prompts are templates in `prompts/`, embedded in the binary.
- `llm`: provider-neutral request types and the Anthropic client; the only package that imports the SDK.
- `inquiry`: owns inquiries and messages in Postgres. Used by `orchestrator` and `inbox`. `SendMessageToTenant` saves a message and sends it through `gateway` in one transaction, so a failed send saves nothing; `AppendMessage` only saves.
- `inbox`: HTTP API for the React frontend. Identifies the manager and goes through `inquiry` for data, no SQL of its own.

`cmd/server` runs one HTTP server. Each service with HTTP routes exposes `RegisterRoutes(*router.Group)` and is mounted under its own prefix (`/gateway`, later `/inbox`). `POST /gateway/inbound` drives the whole flow without Telegram and must only exist when `env` is `dev`.

`IngestInboundMessage` only queues the message. Each tenant has an in-memory queue and their messages are handled one at a time, in order, so that two quick messages can't open two inquiries; tenants don't wait for each other. All agent work on one message has a time limit (`agentTimeout`), and running out of it counts as an LLM failure.

A message with one of the `emergencyKeywords` skips this queue and all agents. It always opens a new inquiry with the category `emergency`, and the tenant gets the fixed `emergencyReply`. If the categorizer returns `emergency`, the same happens (`handleEmergency`).

Per message: resolve tenant → load the tenant's recent history → historic agent matches an existing inquiry or returns null → categorizer (new inquiries only) → save the tenant's message → process agent replies and may call tools → save the reply → send.

The process agent answers the last message of the inquiry it is given. It only gets the instructions (`prompts/process-*.md`) and the tools (`toolsFor`) of the inquiry's category. An inquiry without a category has its own: the agent asks what it is about if the message is too vague, calls `update_category` once the topic is clear, and hands everything else to the manager. After `update_category`, the orchestrator processes the same message again in a new conversation, with the new category's instructions and tools. The process agent never gets an inquiry with the category `emergency`. If an emergency comes up in another inquiry, it involves the manager with the reason `emergency`, and the category stays.

Tools are actions (`involve_manager`, `create_maintenance_case`, `resolve_inquiry`), lookups (`check_maintenance_case`) or `update_category`. The orchestrator runs all calls of a turn, then sends the turn's text to the tenant. It hands the results back to the agent for another turn instead if one of them is a lookup or a rejected call, or if the turn has no text, which is common: models often call a tool without writing anything, and newer ones can return the text as hidden thinking.

Secrets come from the environment only, never `backend/config.yml`. A package with settings declares its own `Config` struct and takes it as an argument; `internal/config` composes and loads them, and only `cmd/server` imports it.

The existing platform is stubbed in Postgres (`platform` schema). Maintenance cases are opened, read and updated only through `ExternalPlatformStub`, which has its own connections and never joins an `inquiry` transaction. Case status is read from the stub each time it is needed, never copied onto the inquiry.

A case is `open`, `scheduled`, `cancelled` or `done`. Only managers change it, through `inbox`, and never back to `open`. `inquiry.UpdateMaintenanceCase` then sends the tenant a fixed message in the case's inquiry, except for a visit before today (UTC, in the API and the frontend). If it can't be sent, the change stays and the manager is told.

An inquiry is resolved in three ways: by the manager through `inbox`, which refuses if there is a message they haven't seen; by the bot with `resolve_inquiry`, unless its case is open or scheduled or the manager is needed; or by closing its case, once the tenant is told, unless it is `needs_manager`. `resolved_at` is kept when it is reopened.

## Invariants

- Only `gateway` decides the tenant id. It never comes from message text or LLM output.
- Tool-call arguments supply only the case description, the escalation reason and the category; tenant and inquiry ids come from the orchestrator's context.
- If the historic agent returns an inquiry id that wasn't in the list it was given, treat the message as a new inquiry.
- Every inquiry or maintenance case read or write is scoped to a tenant or a manager. Out of scope returns "not found". The `platform` tables have no row-level security, so there the query's filter is the only check.
- The server connects as role `reltix_app` so row-level security applies. Each transaction on `inquiry` tables sets exactly one of `app.tenant_id` or `app.manager_id`, locally to the transaction. Queries still filter explicitly.
- Prompts contain only the current tenant's data. It goes into an agent's YAML input, never into a prompt template.
- `inquiry.Create` escalates an inquiry with the category `emergency` in the same transaction, so the manager always has it. The escalation reason `emergency` is never replaced by another one. The inbox marks and sorts emergencies by this reason, not by the category.
- `handled_by` says who answers the tenant; `escalation_reason` only says why the manager was called, and stays after the inquiry is resolved. Check `Inquiry.HandledBy` to decide whether the bot answers, never the reason or `status`.
- The manager handles an inquiry from their first reply, or once they are called to it, until it is resolved. New tenant messages are saved to it, but the bot doesn't answer them. `AppendMessage` and `SendMessageToTenant` then set it to `waiting_on_tenant` after a manager's message and back to `needs_manager` after the tenant's. Messages about a maintenance case are the system's and don't change it.
- If the manager replies while the agents work on a message, the bot's reply is dropped.
- Resolving hands the inquiry back to the bot, which answers later messages in it. It stays `resolved` unless the manager is called or writes in it. An inquiry with the reason `emergency` stays with the manager even when resolved, so the process agent never gets one with that category.
- On LLM failure, or if a tool fails on our side, set the inquiry to `needs_manager` and send a holding reply; it shows at the top of the inbox. The same goes for a bot reply that can't be sent, with the reason `reply_unavailable` instead of `llm_unavailable`. Both leave `handled_by` as it is, so the bot answers the next message, but the inquiry stays `needs_manager` until the manager replies or resolves it. If the agent had already involved the manager, its reason is kept.
- An unknown sender gets a generic reply.

## Working with me

Never assume anything or make a judgment call on your own. When something is unclear or has more than one reasonable answer, ask first.
