# Reltix case study

A tenant reports a repair to a Telegram bot and asks for its status; a property manager works the inquiry in a web inbox.

The bot asks for missing details, opens a maintenance case, tells the tenant its status and answers general questions about the building. Everything else goes to the manager, also when the LLM fails. In an emergency, the tenant gets fixed safety advice and the manager gets the inquiry. In the inbox, managers see their tenants' inquiries, reply, schedule or close cases, and resolve inquiries. Once a manager replies, the bot stays out of that inquiry until it is resolved.

Decisions and known limitations are in the [engineering notes](docs/Engineering%20notes.md).

## Setup

Requires Docker and an [Anthropic API key](https://platform.claude.com/settings/keys).

```sh
cp .env.example .env      # from the repo root; set RELTIX_LLM__API_KEY in it
docker compose up -d      # Postgres, migrations with demo data, pgAdmin, server, frontend
```

- Inbox: http://localhost:5173
- Server: http://127.0.0.1:8080
- pgAdmin: http://localhost:5050 (login in `compose.yml`, database credentials in `.env`)

The first start downloads dependencies and compiles, so the inbox can fail to load at first. Follow it with `docker compose logs -f backend frontend`. After changing server code, run `docker compose restart backend`.

### Telegram bot

Optional: without it, send messages with `curl` (see [Try it](#try-it)).

1. In Telegram, send `/newbot` to [@BotFather](https://t.me/BotFather) and follow its steps to get a token. Then send `/setjoingroups`, pick the bot and choose Disable: the server ignores group chats.
2. Set `RELTIX_GATEWAY__TELEGRAM_BOT_TOKEN` in `.env` and run `docker compose up -d backend` (`restart` doesn't pick up changes to `.env`). Run only one server per bot.
3. Open your bot in Telegram and press Start. It doesn't know you yet, so the server logs your user id as `telegram_user_id`:

   ```sh
   docker compose logs backend | grep "unknown sender"
   ```

4. Link that id to a demo tenant, here Aghateymur Hasanzade, a tenant of Mia Keller:

   ```sh
   docker compose exec postgres psql -U reltix -d reltix -c \
     "UPDATE platform.tenants SET telegram_user_id = <your id> WHERE name = 'Aghateymur Hasanzade'"
   ```

The bot answers your next message.

## Try it

1. Send the bot "kitchen tap is leaking". Without a bot token, do it as Anna Schmidt, also a tenant of Mia Keller:

   ```sh
   curl -i http://127.0.0.1:8080/gateway/inbound \
     -d '{"telegram_user_id": 1001, "text": "kitchen tap is leaking"}'
   ```

2. Open the inbox as Mia Keller. The bot's answer shows up in the inquiry after a few seconds.
3. Answer its question, for example with "since yesterday". It opens a maintenance case.
4. Schedule a visit: click the case at the top of the inquiry. The tenant gets a message with the date.
5. Ask when someone is coming.

Also try "I smell gas in the kitchen": it skips the LLM and is answered at once.

With a token set, `curl` only works fully for the tenant you linked: replies to the others can't be sent, so their inquiries go to the manager.

## Configuration

Defaults are in `backend/config.yml`; `RELTIX_*` environment variables override them. Secrets come from the environment only.

| Variable | Default |
| --- | --- |
| `RELTIX_LLM__API_KEY` | required |
| `RELTIX_INQUIRY__DATABASE_URL` | required, set in `.env.example` and `compose.yml` |
| `RELTIX_GATEWAY__TELEGRAM_BOT_TOKEN` | none: the server doesn't use Telegram |
| `RELTIX_ENV` | `dev` (or `prod`) |
| `RELTIX_HTTP__ADDR` | `127.0.0.1:8080` |
| `RELTIX_INBOX__FRONTEND_ORIGIN` | `http://localhost:5173` |
| `RELTIX_AGENT__<AGENT>__MODEL`, `__MAX_TOKENS`, `__EFFORT` | see `backend/config.yml`; the agents are `INQUIRY_SUMMARY`, `HISTORIC`, `CATEGORIZER` and `PROCESS` |

In Docker, the server only gets the variables listed under `backend` in `compose.yml`; add any other override there.

## Tests

Requires Go 1.27+ and the Postgres container. From the repo root:

```sh
set -a; source .env; set +a    # without it, the database tests are skipped
cd backend && go test ./...
```

About 200 live cases test the prompts on the real models. They cost money, take a few minutes and can fail by chance, so they only run on request:

```sh
RELTIX_LIVE_TESTS=1 go test ./internal/agent ./internal/orchestrator -run TestLive -parallel 8
```

## Simulated integrations

- **Existing platform:** tenant records, maintenance cases and the manager of each tenant are a stub in the `platform` schema in Postgres. The migrations seed two managers, seven tenants and nine inquiries. The tenants' Telegram ids are 1001 to 1007, except for Aghateymur Hasanzade (830012693).
- **Building facts:** quiet hours, office hours and the like are made up, and the same for every building. They are in `backend/internal/agent/prompts/building-info.md`.
- **Manager login:** you pick a manager in the inbox, and the server trusts the `X-Manager-ID` header, so a caller can claim to be any manager.
- **Incoming messages:** `POST /gateway/inbound` stands in for Telegram and trusts the sender id it gets. It only exists when `RELTIX_ENV` is `dev`.

## Docs

- [Challenge](docs/Product%20Engineering%20Challenge.md)
- [Product notes, technical plan and slice spec](docs/Tenant%20self-service%20notes.md)
- [Engineering notes](docs/Engineering%20notes.md): key decisions, deviations from the plan, known limitations and next work
- [AI workflow notes](docs/AI-NOTES.md)
