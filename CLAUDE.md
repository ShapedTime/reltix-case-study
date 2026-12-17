# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

Demo slice for a take-home challenge: a tenant reports a repair to a Telegram bot and asks for its status; a property manager works the inquiry in a web inbox.

Stack: Go with pgx, PostgreSQL, Vite + React. Ask before adding any other dependency or framework, backend or frontend.

## Scope

The spec is the "Part 2 slice" section of `docs/Tenant self-service notes.md` (flow, boundaries, acceptance criteria). Table and endpoint shapes are in its "Technical Plan" section.

Everything else in that file, and `docs/system design diagram (Claude draft).md`, describes the full product. Deliberately not built here: queues/outbox (PGMQ), tool-engine, verifier agent, webhooks, separate services, HTTP between services.

## Principles

SOLID and DRY, but KISS and YAGNI win when they conflict. This is a demo:

- Interfaces only where packages meet, so tests can script a misbehaving agent or a failing LLM. None for a single implementation inside a package.
- No config options or abstractions for needs the slice doesn't have.

## Commands

The frontend is not scaffolded yet. Update this section when it lands.

```sh
docker compose up -d                                # Postgres :5432, pgAdmin :5050, applies db-scripts/migrations; from the repo root
# from backend/
go run ./cmd/server
go vet ./...
go test ./...
go test ./internal/orchestrator -run TestName       # single test
# from frontend/
npm run dev
npm run build
```

`POST /gateway/inbound {telegram_user_id, text}` drives the whole flow without Telegram.

## Architecture

One Go binary. `cmd/server` wires the `internal/` packages that call each other through interfaces:

- `gateway`: polls Telegram, resolves the sender to a tenant via the tenant-records stub, sends replies.
- `orchestrator`: runs the flow below. The only caller of the agents.
- `agent`: LLM calls (historic, categorizer, main).
- `inquiry`: owns inquiries and messages in Postgres. Used by `orchestrator` and `inbox`.
- `inbox`: HTTP API for the React frontend. Identifies the manager and goes through `inquiry` for data, no SQL of its own.

`cmd/server` runs one HTTP server on `127.0.0.1:8080`. Each service with HTTP routes exposes `Routes()` and is mounted under its own prefix (`/gateway`, later `/inbox`).

Per message: resolve tenant → load the tenant's recent history → historic agent matches an existing inquiry or returns null → categorizer (new inquiries only) → main agent replies and may call the create-maintenance-case tool → save → send.

The existing platform (tenant records, maintenance cases, manager-to-tenant mapping) is stubbed in Postgres. Case status is read from the stub each time an inquiry is loaded, never copied onto the inquiry.

## Invariants

- Only `gateway` decides the tenant id. It never comes from message text or LLM output.
- Tool-call arguments supply only the description; tenant and inquiry ids come from the orchestrator's context.
- If the historic agent returns an inquiry id that wasn't in the list it was given, treat the message as a new inquiry.
- Every inquiry read or write is scoped to a tenant or a manager. Out of scope returns "not found".
- Prompts contain only the current tenant's data.
- On LLM failure, set the inquiry to `needs_manager` and send a holding reply; it shows at the top of the inbox.
- An unknown sender gets a generic reply.
