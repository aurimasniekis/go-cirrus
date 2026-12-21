# Cirrus

Cirrus is a self-hosted weather service. It collects current conditions,
forecasts, history, air quality and official warnings for your places from
several weather providers, keeps them in one SQLite database, and serves
them to people, automations and AI agents.

It is one Go binary with the web interface embedded. It is managed through
the web interface, a REST API and Terraform (through
[TerraLink](docs/terralink.md)), and agents read it through MCP.

## Features

- **Several providers, side by side.** Open-Meteo, Meteo.lt, MET Norway
  and MeteoAlarm. Every value records which provider supplied it, how it
  was produced and when it was fetched. Forecasts from different providers
  are compared, never averaged into one.
- **Per-location source order.** Each location lists its providers in
  order. Current conditions fall back metric by metric; a forecast comes
  from the first provider that answers, and metrics it lacks are filled
  from the next ones.
- **History and accuracy.** Observations, daily summaries and every
  forecast as it was made, with backfills and retention. Forecast accuracy
  per provider and lead time, and forecast changes between runs.
- **Official warnings.** MeteoAlarm warnings for 38 countries, matched to
  locations and followed through their CAP lifecycle, with the text kept
  as issued.
- **Rules.** Conditions on current, forecast, daily and warning data, with
  minimum duration, cooldown and hysteresis.
- **Events.** Weather, warning, rule and provider events, published to
  [Pulse](docs/pulse.md) and to signed webhooks from a transactional
  outbox.
- **MCP.** 19 read-only tools for AI agents. Each client has its own
  token, location grants, coordinate precision, history limit and rate
  limit.
- **Operations.** Users with roles and optional OIDC single sign-on, scoped
  API tokens, a tamper-evident audit log, Prometheus metrics, health
  endpoints, a change feed and CSV and JSON export.

## Quick start

### Docker Compose

```sh
git clone https://github.com/aurimasniekis/go-cirrus.git
cd go-cirrus
cp deploy/cirrus.env.example deploy/cirrus.env
$EDITOR deploy/cirrus.env       # external URL and first password
docker compose -f deploy/docker-compose.yml up -d --build
```

Open the external URL (by default <http://localhost:8090>) and sign in as
`admin` with the password from `cirrus.env`. Then remove the password from
the file.

### From source

Requires Go (the version in `go.mod`), Node and pnpm.

```sh
make web
make build
CIRRUS_BOOTSTRAP_PASSWORD='choose-a-long-password' ./bin/cirrus serve
```

Cirrus listens on <http://127.0.0.1:8090> and keeps its data in `./data`.

A new installation starts with Open-Meteo, Meteo.lt and MeteoAlarm.
MET Norway is added once someone has accepted its terms. Next steps,
including the first location, are in
[Installation](docs/installation.md#first-steps).

## Documentation

| Document | Covers |
|---|---|
| [Installation](docs/installation.md) | Docker, Compose, building from source, the first administrator, reverse proxies |
| [Configuration](docs/configuration.md) | Startup options, environment variables, secrets and runtime settings |
| [Architecture](docs/architecture.md) | Packages, data flow, storage, background jobs and security boundaries |
| [Weather model](docs/weather-model.md) | Metrics, provenance, sources, rules |
| [Providers](docs/providers.md) | What each provider supplies, and adding a provider |
| [Data licensing](docs/data-licensing.md) | Provider licences and terms, and what they require of you |
| [Event model](docs/event-model.md) | Event types and payloads |
| [Pulse](docs/pulse.md) | Publishing events to Pulse |
| [Integrations](docs/integrations.md) | Management API, API tokens, webhooks, change feed, export, metrics, health |
| [MCP](docs/mcp.md) | MCP clients, grants and tools |
| [TerraLink](docs/terralink.md) | Managing Cirrus with Terraform |
| [Backup and restore](docs/backup-restore.md) | Backing up the database and the master key |
| [Implementation plan](docs/implementation-plan.md) | How Cirrus was built and its known limitations |
| [Contributing](CONTRIBUTING.md) | Conventions for changes |
| [Security](SECURITY.md) | Reporting vulnerabilities |

The OpenAPI document is in [`api/openapi.yaml`](api/openapi.yaml) and is
served by every instance at `/api/v1/openapi.json`.

## Weather data licensing

The Apache 2.0 licence covers Cirrus's code, not the weather data it
collects. Each provider's data comes with its own licence and terms, and
running Cirrus makes you responsible for following them. In short:

- **MET Norway:** a person must accept its terms, and requests must carry
  a contact address you read (set it in the general settings).
- **Open-Meteo:** the free API is for non-commercial use; commercial use
  needs an API key or your own instance.
- **Meteo.lt:** CC BY-SA 4.0. Data derived from it that you share stays
  under ShareAlike.
- **MeteoAlarm:** its notice must be shown with its warnings, and their
  content must not be altered.

Cirrus attaches attribution to every answer, export and event that uses a
provider's data. Read [Data licensing](docs/data-licensing.md) before you
enable a provider or publish its data.

## License

Cirrus is licensed under the [Apache License 2.0](LICENSE).
