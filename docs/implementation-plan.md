# Implementation plan

This page records how Cirrus was built: the phases in the order they were
delivered, what each one added, and what is known to be missing or
limited. The commit named in each phase is the one that delivered it.

## Phases

| # | Phase | Commit | Delivered |
|---|---|---|---|
| 1 | Scaffold and weather core | `feat: scaffold Cirrus with weather domain, providers and storage` | The service template (go-x infrastructure, huma API, SQLite store, web shell) taken from Chronicle. The weather model (`weather`), the SSRF-safe fetch client (`fetch`), the adapter model and contract test (`provider`), adapters for Open-Meteo, Meteo.lt, MET Norway and MeteoAlarm with recorded-response and live tests, the catalog of providers and locations (`catalog`), weather storage (`wxstore`) and the weather schema. |
| 2 | Collection | `feat(collector): schedule collection jobs and backfills` | One job per location, provider and capability, kept in line with the catalog; jitter, concurrency limits, backoff that honours `Retry-After`; attempts that feed provider health; backfills of past data and an initial backfill for new locations. |
| 3 | Reading weather | `feat(wxview): answer current, forecast, comparison, history and accuracy` | Current conditions with per-metric provenance and fallback, forecasts from one provider by preference, comparisons side by side, history and forecast accuracy (MAE, bias, RMSE, Brier). |
| 4 | Official warnings | `feat(alerts): keep official warnings through their CAP lifecycle` | Ingestion per country feed, matching to locations by area code, polygon or country, the CAP lifecycle, and the withdrawn state for warnings that leave the feed. Text kept as issued, with attribution and notice. |
| 5 | Rules | `feat(rules): evaluate weather rules with hysteresis, duration and cooldown` | Conditions on current, forecast, daily and warning data, three-valued logic, minimum duration, cooldown, hysteresis, and a test mode that stores and publishes nothing. |
| 6 | Events | `feat(publish): publish weather, warning, rule and provider events` | The transactional outbox to Pulse and webhook deliveries; weather, warning, rule and provider events; coordinates by location privacy. See [event model](event-model.md). |
| 7 | More answers | `feat(wxview): answer air quality, past forecasts, changes, statistics and windows` | Air quality, the forecast as made at a past time, forecast changes, statistics with missing dates, and weather windows. |
| 8 | MCP | `feat(mcp): serve 19 read-only weather tools to scoped MCP clients` | MCP clients with location grants, arbitrary points as temporary locations, coordinate disclosure levels, history limits and tool limits; 19 read-only tools. See [MCP](mcp.md). |
| 9 | Management API | `feat(api): manage providers, locations, weather, rules, clients and publishing` | `/api/v1` for everything the web interface does, the CSV and JSON export, and the generated `api/openapi.yaml`. |
| 10 | TerraLink | `feat(terralink): manage locations, providers, rules, MCP clients, webhooks and settings` | The `cirrus` Link: six resources and three data sources, write-only secrets, location removal that keeps history. See [TerraLink](terralink.md). |
| 11 | Wiring | `feat(app): wire collection, warnings, rules, publishing and MCP into the server` | Collected data flows on to warnings, rules and events; rules evaluate every minute; seeding of the providers that need no key or terms; OIDC single sign-on; retention; Prometheus metrics; the MCP argument shim; an end-to-end scenario test on recorded responses. |
| 12 | Build | `build: drop the CalDAV test server from CI and the Makefile` | Chronicle's CalDAV test server removed; `make live` runs the tests against the real provider APIs. |
| 13 | Documentation | `docs: describe the weather model, events, Pulse, MCP and data licensing` | [Weather model](weather-model.md), [event model](event-model.md), [Pulse](pulse.md), [MCP](mcp.md) and [data licensing](data-licensing.md). |
| 14 | Fixes | the commits after phase 13 | Weather windows start at the current minute; the `collection_jobs` metric is reported again; no `alert.ended` for a warning that was over before Cirrus first read it; forecasts fill metrics their source lacks from the next sources (listed under `supplements`), without splitting a total the source gives; Pulse cannot be enabled without credentials, and waiting events retry as soon as its settings change. |

Fixes between the phases:

- `fix(catalog): bind locations to providers added after them`: a provider
  added after a location now binds to it, so warnings match.
- `fix(catalog): write provider sites in short batches and revive locations by a former slug`:
  storing Meteo.lt's 2,400 places no longer holds the database writer for
  over a second, and creating a location with a slug a removed location
  used brings that location back with its history.

## Done

- Collection from four providers, with per-instance configuration, API
  keys sealed at rest, terms acceptance, rate limits and HTTP caching.
- Multi-source weather with per-metric provenance and freshness; forecasts
  compared side by side, never averaged.
- History: observations, daily summaries, forecast snapshots and air
  quality, with backfills and retention.
- Forecast accuracy against measurements, per provider and lead time.
- Official warnings through their whole lifecycle, verbatim.
- Rules with hysteresis, duration and cooldown.
- Events to Pulse and signed webhooks, from a transactional outbox.
- MCP and the agent API for scoped, read-only agent access.
- The management API, the change feed, the export, Prometheus metrics and
  health endpoints. See [integrations](integrations.md).
- Terraform management through TerraLink.
- The web interface.
- Documentation of installation, configuration, architecture, backup and
  integrations.

## Verification

- **Checked against the live services:** Open-Meteo, Meteo.lt, MET Norway
  forecasts and MeteoAlarm (`make live`).
- **Everything else** was verified with recorded responses and tests:
  unit tests per package, the provider contract test, the TerraLink tests,
  and the end-to-end scenario test in `internal/app`.

## Known limitations and follow-ups

- **MCP tool arguments go through a shim.** go-x `mcpserver` v0.2 gives a
  tool with a request body a single `body` argument, which agents often
  get wrong. `internal/app/mcpflat.go` lifts the body's properties to
  top-level arguments and carries each one to the agent API in an HTTP
  header, so a string argument that contains a newline is refused.
  Follow-up: an option in go-x `mcpserver` to flatten object bodies into
  top-level arguments has been requested; the shim goes once it exists.
- **MET Norway needs a person.** Someone must read and accept its terms
  before the instance is used, and set the operator contact (the
  `general` settings section) that goes into the User-Agent. A new installation
  therefore does not include MET Norway.
- **Meteo.lt data is CC BY-SA 4.0.** Data derived from it and shared
  onward stays under ShareAlike. See
  [data licensing](data-licensing.md#meteolt-lhmt).
- **MeteoAlarm's notice must be shown** with its warnings, and warning
  content must not be altered. Cirrus keeps the text as issued and passes
  the notice along; showing it is the duty of whatever displays the
  warnings. See [data licensing](data-licensing.md#meteoalarm-eumetnet).
- **The web interface was rebuilt from the Chronicle base**, the service
  template Cirrus started from.
- **Meteo.lt's step direction is assumed.** Its documentation does not say
  whether a forecast step ends or starts at its time stamp; Cirrus treats
  it as ending there (see [providers](providers.md)).
- **MET Norway's MetAlerts** (Norwegian warnings) are not implemented;
  warnings come from MeteoAlarm.
- **No backup command.** Backups are taken with SQLite tools or
  filesystem snapshots; see [backup and restore](backup-restore.md).
