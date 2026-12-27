# Changelog

All notable changes to Cirrus are recorded here. The format follows [Keep a Changelog](https://keepachangelog.com/),
and versions follow [Semantic Versioning](https://semver.org/). Release notes for tagged versions are also
generated from Conventional Commits by the release workflow.

## [Unreleased]

### Changed

- A change is stored only while its caller may make it. The session or token, the account and the permission are
  confirmed again in the transaction that writes, for people, API tokens, Terraform and what an MCP client's question
  stores. A request that was let in can be answered `401` or `403`; nothing of the refused change is stored and the
  audit log records it as `denied`, with the reason `access_ended` or `permission_removed`.
- Changes of one's own account and API tokens are stored only while the session that asks is still valid; a refused one
  is in the audit log as `failure` with the reason `account_changed`.
- An administrator's reset of a user's two-factor authentication ends all of that user's sessions.
- An administrator's reset of a user's password or two-factor authentication, and disabling or deleting the account,
  revoke all of that user's API tokens permanently: scripts and Terraform need a new token. A password people change
  themselves keeps their tokens. The audit entry says how many in its `tokens_revoked` detail. Tokens of an account that
  is disabled already are revoked the next time the account is changed.
- Terraform's replacement of an MCP client token (`token_version`) issues the new token and revokes the old one in one
  change: if that fails, the apply fails and the old token stays.
- Unlinking a single sign-on identity ends the user's other sessions that signed in through that issuer.
- Linking an identity to an account with two-factor authentication needs a session that passed the second factor.
- If the other sessions cannot be ended after a password change, all of the user's sessions end.
- An `Authorization` header of a scheme other than `Bearer`, such as `Basic`, is ignored, and the session counts.
  `Bearer` without a token is answered with `401`.
- In the audit log, `actor.via` is `session` or `token` and `actor.run` holds its ID. Entries written by earlier
  versions keep `token <id>` in `actor.via`. Cirrus's own work, such as automatic backfills, is recorded under the name
  of the part that did it.

## [0.3.0] - 2026-12-26

### Changed

- On desktop the sidebar and page headers are roomier, the History, Rules & Alerts and MCP & Events pages show their
  section's icon beside the title, and a location's page is as wide as the list of locations.
- In tables, the column of long text is cut off instead of pushing other columns out of view. On narrower desktop
  windows the audit log names the target under the action, and collection jobs and backfills name their error the same
  way. Cut-off text can be read by hovering over it.
- On narrower desktop windows API tokens show "Last used" under the name.

### Fixed

- Locations → Removed also listed locations that had not been removed, offering to restore them or delete their history.

## [0.2.0] - 2026-12-21

### Added

- Users can link a single sign-on identity to their existing account (Settings → Authentication) and unlink it again.
- Home shows warnings as a summary box with the count; only severe and extreme warnings are expanded, the rest open on
  demand. Home remembers the last location viewed in the browser.

### Fixed

- Saving settings or a user no longer fails with "ETag no longer matches" behind a reverse proxy that compresses
  responses (weak or suffixed ETags in `If-Match` are accepted).
- Home showed warnings of every location instead of only the chosen one.
- MeteoAlarm warnings from Belgium, Bulgaria, France, Hungary and Ireland, which name their areas by NUTS or FIPS codes,
  now reach their locations, also for regions bound by hand and while MeteoAlarm is disabled. The Sources tab lists
  each warning area once.
- Screenshots on the documentation site render instead of showing as raw tags.

## [0.1.0] - 2026-12-21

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

[Unreleased]: https://github.com/aurimasniekis/go-cirrus/compare/v0.3.0...HEAD
[0.3.0]: https://github.com/aurimasniekis/go-cirrus/compare/v0.2.0...v0.3.0
[0.2.0]: https://github.com/aurimasniekis/go-cirrus/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/aurimasniekis/go-cirrus/releases/tag/v0.1.0
