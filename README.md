# Reltix case study

A tenant reports a repair to a Telegram bot and asks for its status; a property manager works the inquiry in a web inbox.

**Status:** the repair flow works end to end. The server receives a tenant's message from a Telegram bot or the development endpoint, matches it to one of the tenant's 5 latest inquiries or opens a new one, and answers it. The bot asks for missing details, opens a maintenance case, tells the tenant its status, answers general questions about the building, and hands everything else to the property manager. If the LLM fails, the tenant gets a holding reply and the manager gets the inquiry; the bot answers the next message again. Unknown senders get a generic reply.

In an emergency, the tenant gets fixed safety advice and the manager gets the inquiry. Messages with clear keywords, such as "smell gas", are handled at once, without the LLM. The categorizer catches others that start a new inquiry, and in an existing one the bot alerts the manager and answers by itself. The keywords are in `backend/internal/orchestrator/emergency.go`.

In the web inbox, a manager picks who they are, sees their tenants' inquiries and why each was sent to them, and replies. From their first reply, they answer instead of the bot until the inquiry is resolved. Emergencies that need them are on top, then the others that need them; resolved ones are last. The inbox updates by itself. They also see the maintenance cases, schedule a visit, and mark a case as cancelled or done. The tenant gets a message about each of these, except for a visit in the past.

An inquiry is resolved when the manager clicks Resolve, when its case is closed, or when the tenant tells the bot that nothing is left to do. The bot answers later messages in it, such as a thank-you, and calls the manager if the tenant still needs help. Resolved emergencies stay with the manager.

Messages wait in memory while they are handled, so those in progress are lost if the server stops.

## Setup

Requires Docker.

```sh
cp .env.example .env      # from the repo root; set RELTIX_LLM__API_KEY in it
docker compose up -d      # Postgres, migrations with demo data, pgAdmin, server, frontend
```

Open the inbox on http://localhost:5173. The server runs on http://127.0.0.1:8080. The first start downloads dependencies and compiles, so the inbox can fail to load at first; follow it with `docker compose logs -f backend frontend`.

The containers run the mounted source. The frontend reloads after a change; the server needs `docker compose restart backend`.

### Without Docker for the server and frontend

Requires Go 1.27+ and Node 22.12+. Docker still runs the database:

```sh
docker compose stop backend frontend    # if they are running: they use the same ports
docker compose up -d migrate pgadmin    # also starts Postgres
direnv allow                            # or, in each terminal: set -a; source .env; set +a
cd backend
go run ./cmd/server
```

Then start the frontend in another terminal, from the repo root:

```sh
cd frontend
npm install
npm run dev
```

### Try it

Send a message as a tenant, without Telegram (only available when `env` is `dev`):

```sh
curl -i http://127.0.0.1:8080/gateway/inbound \
  -d '{"telegram_user_id": 1001, "text": "kitchen tap is leaking"}'
```

The answer takes a few seconds. It shows up in the inbox (Anna Schmidt is a tenant of Mia Keller) and, without a Telegram bot token, in the server's log. With a token, sending it fails for tenants that aren't linked to a Telegram account (see below), so the manager gets the inquiry instead.

Answer the bot's question the same way, for example with "since yesterday", and it opens a maintenance case. Schedule a visit in the inbox: click the case below the inquiries, or at the top of its inquiry. The tenant gets a message with the date. Then ask when someone is coming.

Report an emergency. With a keyword, as here, the answer comes at once:

```sh
curl -i http://127.0.0.1:8080/gateway/inbound \
  -d '{"telegram_user_id": 1001, "text": "I smell gas in the kitchen"}'
```

Read the inbox API as a manager. The other seeded manager's id ends in 2:

```sh
curl http://127.0.0.1:8080/inbox/managers
curl -H 'X-Manager-ID: a0000000-0000-4000-8000-000000000001' http://127.0.0.1:8080/inbox/inquiries
curl -H 'X-Manager-ID: a0000000-0000-4000-8000-000000000001' http://127.0.0.1:8080/inbox/inquiries/<id>
```

Reply to the tenant as the manager. Without a Telegram bot token, the reply is only saved and logged. With one, it fails for tenants that aren't linked to a Telegram account:

```sh
curl -H 'X-Manager-ID: a0000000-0000-4000-8000-000000000001' http://127.0.0.1:8080/inbox/inquiries/<id>/reply \
  -d '{"text": "Someone will come by tomorrow morning."}'
```

Resolve an inquiry. `last_message_at` is the value from the inquiry as you last read it; if there is a newer message, the answer is 409:

```sh
curl -i -X PATCH -H 'X-Manager-ID: a0000000-0000-4000-8000-000000000001' http://127.0.0.1:8080/inbox/inquiries/<id> \
  -d '{"status": "resolved", "last_message_at": "<last_message_at>"}'
```

List the maintenance cases and schedule a visit. The other statuses are `cancelled` and `done`, both without a date; a case can't go back to `open`. If the message to the tenant can't be sent, the change is still saved and `notification_failed` is true:

```sh
curl -H 'X-Manager-ID: a0000000-0000-4000-8000-000000000001' http://127.0.0.1:8080/inbox/maintenance-cases
curl -X PATCH -H 'X-Manager-ID: a0000000-0000-4000-8000-000000000001' http://127.0.0.1:8080/inbox/maintenance-cases/<id> \
  -d '{"status": "scheduled", "scheduled_for": "2030-05-17"}'
```

pgAdmin runs on http://localhost:5050. Its login is in `compose.yml`; the database credentials are in `.env`.

### Telegram bot

Optional. Without a token the server runs but doesn't poll Telegram.

1. In Telegram, send `/newbot` to [@BotFather](https://t.me/BotFather) and choose a name and a username ending in `bot`. Then send `/setjoingroups`, pick the bot and choose Disable: the server ignores group chats.
2. Set `RELTIX_GATEWAY__TELEGRAM_BOT_TOKEN` in `.env` to the token you got, and run `docker compose up -d backend` (`restart` doesn't pick up changes to `.env`). Run only one server per bot.
3. Open `https://t.me/<bot username>`, press Start and send a message. You get the generic reply for unknown senders, and `docker compose logs backend` shows your `telegram_user_id`.
4. Link your account to a demo tenant, here Aghateymur Hasanzade (830012693):

   ```sh
   docker compose exec postgres sh -c 'psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "UPDATE platform.tenants SET telegram_user_id = <your id> WHERE telegram_user_id = 830012693"'
   ```

The bot answers your next message.

## Configuration

Defaults are in `backend/config.yml`. Override them with `RELTIX_*` environment variables, using `__` between levels:

| Key | Variable | Default |
| --- | --- | --- |
| `env` | `RELTIX_ENV` | `dev` (or `prod`) |
| `http.addr` | `RELTIX_HTTP__ADDR` | `127.0.0.1:8080` |
| `inbox.frontend_origin` | `RELTIX_INBOX__FRONTEND_ORIGIN` | `http://localhost:5173` |
| `gateway.telegram_bot_token` | `RELTIX_GATEWAY__TELEGRAM_BOT_TOKEN` | none, optional (no polling without it) |
| `inquiry.database_url` | `RELTIX_INQUIRY__DATABASE_URL` | none, required |
| `llm.api_key` | `RELTIX_LLM__API_KEY` | none, required (Anthropic API key) |
| `agent.inquiry_summary.model` | `RELTIX_AGENT__INQUIRY_SUMMARY__MODEL` | `claude-haiku-5-5` |
| `agent.inquiry_summary.max_tokens` | `RELTIX_AGENT__INQUIRY_SUMMARY__MAX_TOKENS` | `16000` |
| `agent.inquiry_summary.effort` | `RELTIX_AGENT__INQUIRY_SUMMARY__EFFORT` | the model's default (or `low` … `max`) |
| `agent.historic.model` | `RELTIX_AGENT__HISTORIC__MODEL` | `claude-sonnet-5-5` |
| `agent.historic.max_tokens` | `RELTIX_AGENT__HISTORIC__MAX_TOKENS` | `16000` |
| `agent.historic.effort` | `RELTIX_AGENT__HISTORIC__EFFORT` | the model's default (or `low` … `max`) |
| `agent.categorizer.model` | `RELTIX_AGENT__CATEGORIZER__MODEL` | `claude-haiku-5-5` |
| `agent.categorizer.max_tokens` | `RELTIX_AGENT__CATEGORIZER__MAX_TOKENS` | `16000` |
| `agent.categorizer.effort` | `RELTIX_AGENT__CATEGORIZER__EFFORT` | the model's default (or `low` … `max`) |
| `agent.process.model` | `RELTIX_AGENT__PROCESS__MODEL` | `claude-sonnet-5-5` |
| `agent.process.max_tokens` | `RELTIX_AGENT__PROCESS__MAX_TOKENS` | `16000` |
| `agent.process.effort` | `RELTIX_AGENT__PROCESS__EFFORT` | the model's default (or `low` … `max`) |

In Docker, the server only gets the variables listed under `backend` in `compose.yml`; add any other override there.

Secrets are read from the environment only. The server connects as `reltix_app`, which is subject to row-level security, and refuses to start as a user that bypasses it. `POSTGRES_*` in `.env` is the admin user, for Docker Compose and the tests.

## Tests

```sh
cd backend
go test ./...
```

Requires Go 1.27+. The inquiry tests need the Postgres container and the variables from `.env`; without the variables they are skipped.

## Simulated integrations

The existing platform (tenant records, maintenance cases, manager-to-tenant mapping) is stubbed in the `platform` schema in Postgres. Migrations 000005 and 000006 seed it with two managers and seven tenants, with Telegram ids 1001 to 1007, except for Aghateymur Hasanzade, whose id is 830012693. 000006 also seeds nine inquiries with their messages, dated relative to when it runs.

The building facts the bot answers general questions from, such as quiet hours and office hours, are made up. They are in `backend/internal/agent/prompts/building-info.md` and the same for every building.

Manager login is simulated: the inbox trusts the `X-Manager-ID` header, so a caller can claim to be any manager. A real login with JWTs should replace it.

## Docs

- [Challenge](docs/Product%20Engineering%20Challenge.md)
- [Product notes, technical plan and slice spec](docs/Tenant%20self-service%20notes.md)
