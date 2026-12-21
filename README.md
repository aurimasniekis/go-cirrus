<h1 align="center">Cirrus</h1>

<p align="center">
  <strong>Your weather, from several providers, with the source on every value.</strong><br>
  A self-hosted weather service: forecasts, observations, official warnings and nearby road and river readings in one
  Go binary on SQLite with an embedded web UI, a REST API and an MCP server for assistants.
</p>

<p align="center">
  <a href="https://github.com/aurimasniekis/go-cirrus/actions/workflows/ci.yml"><img src="https://github.com/aurimasniekis/go-cirrus/actions/workflows/ci.yml/badge.svg" alt="CI"></a>
  <a href="https://github.com/aurimasniekis/go-cirrus/releases"><img src="https://img.shields.io/github/v/release/aurimasniekis/go-cirrus?include_prereleases" alt="Release"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/aurimasniekis/go-cirrus" alt="License: Apache-2.0"></a>
  <a href="go.mod"><img src="https://img.shields.io/github/go-mod/go-version/aurimasniekis/go-cirrus" alt="Go version"></a>
  <a href="https://aurimasniekis.github.io/go-cirrus/"><img src="https://img.shields.io/badge/docs-aurimasniekis.github.io-blue" alt="Documentation"></a>
</p>

<p align="center">
  <a href="https://aurimasniekis.github.io/go-cirrus/">Documentation</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="docs/mcp.md">Connect an assistant</a> ·
  <a href="#data-sources-and-attribution">Data sources</a> ·
  <a href="CHANGELOG.md">Changelog</a>
</p>

Cirrus collects current conditions, forecasts, history, air quality and official warnings for your places from
several weather providers, keeps them in one SQLite database, and serves them to people, automations and AI agents.
It is managed through the web interface, a REST API and Terraform (through [TerraLink](docs/terralink.md)); agents
read it through MCP.

<p align="center">
  <img src="site/public/screenshots/home-side-by-side.png" alt="Cirrus home with four capital cities side by side: a warning in force and a 48-hour temperature chart" width="860">
</p>

## Features

- **Several providers, side by side.** Open-Meteo, Meteo.lt and MET Norway for weather, MeteoAlarm for official
  warnings, Via Lietuva for road stations and Meteo.lt for river gauges. Every value records which provider supplied
  it, how it was produced and when it was fetched. Forecasts from different providers are compared, never averaged
  into one.
- **Per-location source order.** Each location lists its providers in order. Current conditions fall back metric by
  metric; a forecast comes from the first provider that answers, and metrics it lacks are filled from the next ones.
- **History and accuracy.** Observations, daily summaries and every forecast as it was made, with backfills and
  retention. Forecast accuracy per provider and lead time, and forecast changes between runs.
- **Nearby roads and rivers.** Readings of road weather stations and river gauges near a location (road surface,
  friction, visibility, water level), kept apart from the location's own weather.
- **Official warnings.** MeteoAlarm warnings for 38 countries, matched to locations and followed through their CAP
  lifecycle, with the text kept as issued.
- **Rules.** Conditions on current, forecast, daily and warning data, with minimum duration, cooldown and hysteresis.
- **Events.** Weather, warning, rule and provider events, published to [Pulse](docs/pulse.md) and to signed webhooks
  from a transactional outbox.
- **MCP.** 20 read-only tools for AI agents. Each client has its own token, location grants, coordinate precision,
  history limit and rate limit.
- **Operations.** Users with roles and optional OIDC single sign-on, scoped API tokens, a tamper-evident audit log,
  Prometheus metrics, health endpoints, a change feed and CSV and JSON export.

## Screenshots

The web interface, on invented data (capital cities and made-up weather). There are more on the
[tour of the web interface](https://aurimasniekis.github.io/go-cirrus/guide/tour).

<table>
  <tr>
    <td width="50%"><img src="site/public/screenshots/location.png" alt="Overview of Vilnius with a wind warning, current conditions and the provider of each value" width="420"><br><sub>A location, with the source of every value</sub></td>
    <td width="50%"><img src="site/public/screenshots/forecast.png" alt="48-hour forecast charts for Vilnius" width="420"><br><sub>Forecast</sub></td>
  </tr>
  <tr>
    <td><img src="site/public/screenshots/nearby.png" alt="Nearby roads and rivers: road surface temperatures and river water levels" width="420"><br><sub>Nearby roads and rivers</sub></td>
    <td><img src="site/public/screenshots/accuracy.png" alt="Forecast accuracy of three providers by lead time" width="420"><br><sub>Forecast accuracy per provider</sub></td>
  </tr>
  <tr>
    <td><img src="site/public/screenshots/rules.png" alt="Weather rules and their state at each location" width="420"><br><sub>Rules</sub></td>
    <td><img src="site/public/screenshots/mcp-clients.png" alt="MCP clients with their locations and limits" width="420"><br><sub>MCP clients</sub></td>
  </tr>
</table>

## Quick start

### Docker

Released versions are published as multi-arch images (`linux/amd64`, `linux/arm64`) to both registries, tagged
with the version (`0.1.0`) and its minor (`0.1`):

- `ghcr.io/aurimasniekis/cirrus`
- `docker.io/aurimasniekis/cirrus`

```sh
docker volume create cirrus-data
docker run -d --name cirrus \
  -p 8090:8090 \
  -v cirrus-data:/data \
  -e CIRRUS_HTTP_EXTERNAL_URL=http://localhost:8090 \
  -e CIRRUS_BOOTSTRAP_PASSWORD='choose-a-long-password' \
  ghcr.io/aurimasniekis/cirrus:0.1.0
```

The images appear with the first release tag. Until then, build one yourself with `make image`.

### Docker Compose

```sh
git clone https://github.com/aurimasniekis/go-cirrus.git
cd go-cirrus
cp deploy/cirrus.env.example deploy/cirrus.env
$EDITOR deploy/cirrus.env       # external URL and first password
docker compose -f deploy/docker-compose.yml up -d --build
```

Open the external URL (by default <http://localhost:8090>) and sign in as `admin` with the password from
`cirrus.env`. Then remove the password from the file. The Compose file can use a released image instead of building
one; see the comment in it.

### Release binaries

Each [release](https://github.com/aurimasniekis/go-cirrus/releases) has archives for Linux, macOS and Windows
(amd64 and arm64) with the web interface embedded, a `checksums.txt`, and the licence and documentation.

```sh
CIRRUS_BOOTSTRAP_PASSWORD='choose-a-long-password' ./cirrus serve
```

### From source

Requires Go (the version in `go.mod`), Node and pnpm.

```sh
make web
make build
CIRRUS_BOOTSTRAP_PASSWORD='choose-a-long-password' ./bin/cirrus serve
```

Cirrus listens on <http://127.0.0.1:8090> and keeps its data in `./data`.

A new installation starts with Open-Meteo, Meteo.lt, MeteoAlarm and Via Lietuva. MET Norway is added once someone
has accepted its terms. Next steps, including the first location, are in
[Installation](docs/installation.md#first-steps).

## Documentation

Everything else is on the documentation site: **<https://aurimasniekis.github.io/go-cirrus/>**. The same guides
are in [`docs/`](docs/):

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

## Data sources and attribution

Cirrus uses the open data of these providers. Each keeps its own licence and terms, and Cirrus attaches the
attribution to every answer, export and event that uses their data:

| Provider | Supplies | Licence | Terms in short |
|---|---|---|---|
| [Open-Meteo](https://open-meteo.com/) | Forecasts, observations, air quality | CC BY 4.0 | Free API for non-commercial use; commercial use needs an API key or your own instance |
| [Meteo.lt (LHMT)](https://api.meteo.lt/) | Lithuanian observations, forecasts, river gauges | CC BY-SA 4.0 | Derived data you share stays under ShareAlike |
| [MET Norway](https://api.met.no/) | Forecasts | NLOD 2.0 and CC BY 4.0 | A person must accept its terms; requests carry a contact address you set |
| [MeteoAlarm](https://meteoalarm.org/) | Official warnings, 38 countries | Re-use permitted under MeteoAlarm's terms (CC BY 4.0-like, with redistribution conditions) | Show its notice with the warnings; do not alter their content |
| [Via Lietuva](https://eismoinfo.lt/open-data) | Road weather stations | CC BY 4.0 | Credit "© AB Via Lietuva, eismoinfo.lt" |

The Apache 2.0 licence covers Cirrus's code, not the weather data it collects. Running Cirrus makes you responsible
for following the providers' terms. Read [Data licensing](docs/data-licensing.md) before you enable a provider or
publish its data.

## License

Cirrus is licensed under the [Apache License 2.0](LICENSE).
