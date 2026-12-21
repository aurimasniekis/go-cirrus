# Changelog

All notable changes to Cirrus are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/),
and versions follow [Semantic Versioning](https://semver.org/). Release notes for tagged versions are also
generated from Conventional Commits by the release workflow.

## [Unreleased]

## [0.1.0] - Unreleased

The first release.

### Added

- Weather from Open-Meteo, Meteo.lt and MET Norway, with provenance (provider, how the value was produced, when it was
  fetched) on every value. Forecasts from different providers are compared, never averaged.
- Per-location source order: current conditions fall back metric by metric, and a forecast comes from the first
  provider that answers, with the metrics it lacks filled from the next ones.
- Current conditions, hourly and daily forecasts, air quality, sun times, summaries, statistics and period comparison.
- History: observations, daily summaries, every forecast as it was made, backfills and retention. Forecast accuracy
  (MAE, bias, RMSE, Brier) per provider and lead time, and forecast changes between runs.
- Official MeteoAlarm warnings for 38 countries, matched to locations and followed through their CAP lifecycle, with
  the text kept as issued.
- Readings of Via Lietuva road weather stations and Meteo.lt river gauges near locations, kept apart from the
  location's own weather.
- Rules on current, forecast, daily and warning data, with minimum duration, cooldown and hysteresis.
- Weather, warning, rule and provider events, published to Pulse and to signed webhooks from a transactional outbox.
- An MCP server with 20 read-only tools; each client has its own token, location grants, coordinate precision,
  history limit and rate limit.
- A web interface (embedded) for weather, locations on Home side by side, nearby roads and rivers, providers, rules
  and settings.
- A REST management API with an OpenAPI document, scoped API tokens, users with roles and optional OIDC single
  sign-on, a tamper-evident audit log, Prometheus metrics, health endpoints, a change feed and CSV and JSON export.
- Terraform management through TerraLink.
- A container image (`ghcr.io/aurimasniekis/cirrus`, `docker.io/aurimasniekis/cirrus`), release binaries for Linux,
  macOS and Windows, and a Docker Compose file.
- Documentation: installation, configuration, architecture, weather model, providers, data licensing, events, Pulse,
  integrations, MCP, TerraLink and backup and restore.

[Unreleased]: https://github.com/aurimasniekis/go-cirrus/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/aurimasniekis/go-cirrus/releases/tag/v0.1.0
