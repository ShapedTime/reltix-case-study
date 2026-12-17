# Reltix case study

A tenant reports a repair to a Telegram bot and asks for its status; a property manager works the inquiry in a web inbox.

**Status:** in progress. The server currently accepts and logs development messages. The agent flow, Telegram polling and the web inbox are not built yet.

## Setup

Requires Go 1.27+ and Docker.

```sh
docker compose up -d      # from the repo root: Postgres, migrations, pgAdmin
cd backend
go run ./cmd/server       # http://127.0.0.1:8080
```

Send a message as a tenant, without Telegram (only available when `env` is `dev`):

```sh
curl -i http://127.0.0.1:8080/gateway/inbound \
  -d '{"telegram_user_id": 1001, "text": "kitchen tap is leaking"}'
```

pgAdmin runs on http://localhost:5050. Its login and the database credentials are in `compose.yml`.

## Configuration

Defaults are in `backend/config.yml`. Override them with `RELTIX_*` environment variables, using `__` between levels:

| Key | Variable | Default |
| --- | --- | --- |
| `env` | `RELTIX_ENV` | `dev` (or `prod`) |
| `http.addr` | `RELTIX_HTTP__ADDR` | `127.0.0.1:8080` |

Secrets are read from the environment only.

## Tests

```sh
cd backend
go test ./...
```

## Simulated integrations

The existing platform (tenant records, maintenance cases, manager-to-tenant mapping) is stubbed in the `platform` schema in Postgres.

## Docs

- [Challenge](docs/Product%20Engineering%20Challenge.md)
- [Product notes, technical plan and slice spec](docs/Tenant%20self-service%20notes.md)
