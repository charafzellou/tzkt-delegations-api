# TzKT delegations API

A Go service that copies Tezos delegation operations from the [TzKT API](https://api.tzkt.io/) into PostgreSQL and serves them over HTTP with [Go Fiber](https://gofiber.io/).

## Status

A prototype written for an [exercise brief](docs/ASSIGNEMENT.md), not production ready.

## How it works

- `app/indexer` copies the delegation history from `/v1/operations/delegations` (10,000 per request, ordered by TzKT id, 500 ms apart), then asks for new delegations every 30 seconds. Each page is stored as it arrives, and a restart resumes after the highest stored id.
- Rows are keyed on the TzKT operation id, so several delegations in one operation group are all kept.
- `app/api` serves the stored rows.

A database created by an earlier version has a `delegations` table without that id. The indexer renames it to `delegations_by_hash` and indexes the history again. Drop the old table once you no longer need it.

The indexer does not revisit rows it has stored, so a delegation from a block later dropped by a chain reorganisation stays in the table.

## Run with Docker Compose

```bash
cp .env.dist .env
```

Fill in `.env`. Inside Compose, use `POSTGRES_HOST=postgres` and `POSTGRES_PORT=5432`.

```bash
docker compose up -d
```

Compose starts the indexer and the API once PostgreSQL is healthy, and restarts the indexer if it fails. The first copy of the history takes a while; the API returns what is stored so far.

`make run` and `make stop` wrap the Compose commands, `make clean-logs` deletes the log files and `make nuke` removes the containers. `nuke` does not remove the built images. `make install` overwrites `.env` with the template before building.

## Run with Go

Needs Go 1.20 or later and a reachable PostgreSQL. The programs read environment variables only, not `.env`, so export them first. Set `POSTGRES_HOST` to your database host. Run each program in its own terminal.

```bash
set -a; source .env; set +a
cd app/indexer && go run .
```

```bash
set -a; source .env; set +a
cd app/api && go run .
```

## API

`GET /xtz/delegations` returns all stored delegations, newest first. `?year=2019` limits them to one year. A `year` that is not four digits gets status 400, and a database error gets status 500.

```bash
curl "http://localhost:3000/xtz/delegations?year=2019"
```

```json
{
  "data": [
    {
      "timestamp": "2019-01-01T00:00:00Z",
      "amount": 125896,
      "delegator": "tz1...",
      "block": 2338084
    }
  ]
}
```

The values above are illustrative. `amount` is in mutez and `block` is the block level. Both are numbers. An empty result is `{}`.

Limits of the current code: there is no pagination and failed operations are included.

## Configuration

| Variable | Use |
|---|---|
| `POSTGRES_HOST`, `POSTGRES_PORT`, `POSTGRES_DB`, `POSTGRES_USERNAME`, `POSTGRES_PASSWORD` | Required by both programs |
| `API_PORT` | API port, default 3000 when run with Go; set it for Compose |
| `PGA_PORT`, `PGA_USERNAME`, `PGA_PASSWORD` | pgAdmin in Compose (username is an email address) |

`.env.dist` also lists `AIR_MODE`, `POSTGRES_DROP` and `HSR_*`, which nothing active uses. Both programs print the database URL with the password masked.

## Project structure

| Path | Contents |
|---|---|
| `app/indexer/` | TzKT importer |
| `app/api/` | Fiber API |
| `docker-compose.yaml`, `Dockerfile.*` | PostgreSQL, pgAdmin, indexer, API |
| `postman/collection.json` | Example requests |

## Tests

```bash
cd app/api && go test ./...
cd ../indexer && go test ./...
```

The indexer tests that need PostgreSQL are skipped unless `TEST_DATABASE_URL` points to a database. They drop and recreate a schema named `indexer_test` in it. CI runs them against a temporary PostgreSQL, builds the Docker images and checks that the Compose database becomes healthy.
