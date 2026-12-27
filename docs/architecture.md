# Architecture

Cirrus is one Go process with one SQLite database. It collects weather
from providers, stores it with its provenance, answers questions about it,
evaluates rules on it and publishes events. The web interface is a React
application embedded in the binary.

```
                 providers (Open-Meteo, Meteo.lt, MET Norway, MeteoAlarm)
                                      ▲
                                      │ fetch (SSRF guard, cache, rate limits)
                                      │
 catalog ──plans──▶ collector ──▶ provider adapters
 (providers,          │
  locations,          ├──▶ wxstore (observations, forecast snapshots, air quality, daily summaries)
  bindings)           └──▶ alerts  (official warnings, CAP lifecycle)
                                      │
                          wxview ◀────┘ reads both, with provenance and freshness
                            │
      ┌─────────────┬───────┴──────┬──────────────┐
      ▼             ▼              ▼              ▼
  management    agent API       rules          publish
  API /api/v1   /agent/v1 +     (states,       (outbox → Pulse,
  (web UI,      MCP /mcp        hysteresis)     webhook deliveries)
  TerraLink)
```

## Packages

| Package | Responsibility |
|---|---|
| `cmd/cirrus` | The command line: `serve`, `create-admin`, `config`, `openapi`, `version`, `healthcheck`. Loads the configuration and calls `app.New`. |
| `internal/config` | The bootstrap configuration: listener, data directory, master key, log, first administrator, OIDC. See [configuration](configuration.md). |
| `internal/app` | Wires everything together (`app.go`), serves HTTP, runs the background jobs and retention. `mcp.go` mounts the agent API and the MCP server; `mcpflat.go` flattens MCP tool arguments. |
| `internal/store` | Opens the database: migrations, encryption keys, audit log, change feed, outbox tables. `collector.go` is the Prometheus collector. |
| `internal/settings` | The runtime settings sections, stored as JSON with a sealed secret per section. |
| `internal/identity` | People: users, roles and permissions (RBAC). |
| `internal/weather` | The weather model: metrics, canonical units and conversion, classifications, conditions, local days, sun times, daily derivation. See [weather model](weather-model.md). |
| `internal/fetch` | The only HTTP client for providers: SSRF guard, User-Agent, HTTP caching and revalidation, request deduplication, per-instance rate limits, `Retry-After`, error classification. |
| `internal/provider` | The adapter interface: what an adapter declares and the reader interface of each capability. |
| `internal/provider/{openmeteo,meteolt,metno,meteoalarm}` | The four adapters. |
| `internal/provider/builtin` | The list of compiled-in adapters and the ones seeded into a new installation. |
| `internal/provider/providertest` | Recorded-response tests and the contract test every adapter passes. |
| `internal/catalog` | Provider instances (with sealed API keys and terms acceptance), locations (aliases, privacy, soft removal), stations, forecast places and warning areas, and the bindings between them. |
| `internal/collector` | Plans one collection job per location, provider and capability (per country for warnings, per provider for station lists), runs them with jitter, concurrency limits and backoff, and runs backfills. |
| `internal/wxstore` | Stores observations, forecast snapshots, air quality and daily summaries. |
| `internal/alerts` | Ingests official warnings, matches them to locations and tracks their CAP lifecycle. |
| `internal/wxview` | Answers questions from stored data: current conditions, forecasts, comparisons, history, statistics, accuracy, air quality, past forecasts, forecast changes and weather windows. Every value carries its source and freshness. |
| `internal/rules` | Evaluates rules per location with three-valued logic, minimum duration, cooldown and hysteresis. |
| `internal/publish` | Turns changes into events: the Pulse outbox and its connection (`pulse.go`), webhooks and their delivery (`webhooks.go`). See [event model](event-model.md). |
| `internal/clients` | MCP clients: grants, coordinate disclosure, history limits, tool limits, tokens, request log. |
| `internal/agentapi` | The read-only API of MCP clients at `/agent/v1`, whose operations are also the MCP tools. See [MCP](mcp.md). |
| `internal/httpapi` | The management API at `/api/v1`: operations, the permission of each, the OpenAPI document, the export and the change feed filter. |
| `internal/terralink` | The TerraLink Link for Terraform. See [TerraLink](terralink.md). |
| `internal/webui` | Serves the embedded web interface from `internal/webui/dist`, built from `web/`. |
| `migrations` | The SQL schema, embedded into the binary. |

Much of the infrastructure comes from go-x modules: `sqlitedb`,
`sqlmigrate`, `keyring`, `auditchain`, `changefeed`, `outbox`, the `auth/*`
modules, `netpolicy`, `mcpserver`, `health`, `metrics` and `httpmw`.

## Wiring

`app.New` builds the services in this order:

1. Load the master key and open the store (which migrates the schema and
   loads the encryption keys).
2. Create the fetch client and the catalog, with the registry of built-in
   adapters.
3. Create wxstore, wxview, the collector, alerts and rules.
4. Create the publisher, the Pulse sink, the outbox relay and the webhook
   service.
5. Connect them with hooks:
   - `Alerts.Changed` → `Publisher.AlertChanged` and `Rules.Changed` →
     `Publisher.RuleChanged`, both in the transaction of the change;
   - `Catalog.Changed` wakes the collector to plan again and asks for the
     warnings to be matched to locations again;
   - the collector's hooks: `Collected` (below), `Alerts` →
     `Alerts.Ingest`, and `Health` → `Publisher.ProviderHealth`.
6. Create the MCP client service, and on a new database seed the provider
   instances that need no key and no acceptance of terms.
7. Set up sessions, API tokens, RBAC, the first administrator, the
   sign-in API, health checks, metrics and the HTTP routes.

`App.Run` starts the listener, then the background jobs, and marks the
server ready.

## Data flow

1. **Planning.** The collector derives the wanted jobs from the active
   locations and the usable provider instances, and brings the
   `collection_jobs` table in line. It plans again when the catalog, the
   collection settings or the network settings change.
2. **Collection.** Every 5 seconds the collector starts due jobs, up to
   the configured concurrency. An adapter fetches through `fetch` and
   returns canonical values. Each attempt is recorded with its outcome.
3. **Storage.** Observations, forecast snapshots, air quality and daily
   summaries go to wxstore. Warnings go to `alerts.Ingest`, which stores
   them as issued, matches them to locations and moves their status; each
   status change publishes in the same transaction.
4. **After a collection** that stored something new (`App.collected`):
   - a `weather` change is written to the change feed;
   - for a saved location, a new hourly forecast publishes
     `weather.forecast_updated`, and new current conditions may publish
     `weather.conditions_changed` or `weather.precipitation_*`;
   - the location's rules are evaluated. A rule entering or leaving
     `active` publishes `rule.triggered` or `rule.resolved`.
5. **Reading.** wxview combines the catalog (the location's sources and
   bindings) with wxstore and alerts. The management API, the agent API
   and MCP tools, rules and the publisher all read through it, so they
   agree.
6. **Publishing.** `Publisher.Emit` writes each event, in the caller's
   transaction, to the outbox (when Pulse is on and the domain is enabled)
   and to `webhook_deliveries` for every matching webhook, and records it
   in `published_events`. The outbox relay and the webhook worker deliver
   after the commit.

## Storage

- **Database.** One SQLite file (`data/cirrus.db`), opened through go-x
  `sqlitedb` with the pure-Go `modernc.org/sqlite` driver: WAL journal,
  one writer connection, a pool of readers, `synchronous=FULL` and
  transactions that retry on `SQLITE_BUSY`. A lock file stops a second
  process from opening the same database.
- **Times** are stored as Unix milliseconds in UTC. An unknown weather
  value is `NULL`, never 0.
- **Migrations** live in `migrations/` as `NNNN_name.sql`, embedded into
  the binary and applied at start by go-x `sqlmigrate`. Before it applies
  any, it writes a consistent copy of the database to `snapshots/` next to
  the database file (`pre-migrate-<time>-v<from>-to-v<to>.db`) and keeps
  the newest 3. A released migration is never edited; changes are new
  files.
- **Module tables.** The go-x modules install their own tables at start:
  authentication (`auth_*`, and `mcp_auth_*` for MCP tokens), the audit
  chain, the change feed, the keyring and the Pulse outbox
  (`event_outbox`).

| Tables | Package |
|---|---|
| `users`, `user_identities`, `user_recovery_codes`, `user_roles`, `idempotency_keys`, `settings` | identity, settings |
| `providers`, `locations`, `location_aliases`, `location_bindings`, `provider_sites` | catalog |
| `collection_jobs`, `collection_attempts`, `backfills` | collector |
| `observations`, `forecast_snapshots`, `forecast_hourly`, `forecast_daily`, `daily_summaries`, `air_quality` | wxstore |
| `weather_alerts`, `weather_alert_locations`, `weather_alert_history` | alerts |
| `weather_rules`, `weather_rule_states`, `weather_rule_history` | rules |
| `mcp_clients`, `mcp_location_grants`, `mcp_requests` | clients |
| `webhooks`, `webhook_deliveries`, `published_events`, `location_event_state` | publish |

Backups are covered in [backup and restore](backup-restore.md).

## Background jobs

All run inside the server process, started by `App.Run`.

| Job | Every | Does |
|---|---|---|
| Collector | 5 s, and when woken | Plans jobs when needed, runs due collection jobs and backfills. |
| Webhook worker | 5 s, and after a commit that queued deliveries | Sends due deliveries (up to 50 a round). |
| Outbox relay | continuously | Publishes outbox messages to Pulse, retrying with backoff; drops messages older than 7 days. |
| Rules | 1 min | Evaluates the rules of every saved location, because durations, cooldowns and data age pass with time. |
| Sweep | 1 min | Moves warnings along by time (onset, expiry, the missing-warning grace) and expires temporary locations. |
| Warning matching | on catalog changes | Matches stored warnings to locations again after a location or provider changed. |
| Retention | 10 min | Deletes what the [retention settings](configuration.md#retention) say is due, and purges removed locations. |
| Housekeeping | 1 h | Purges expired sessions and authentication records, and keeps the latest 50,000 change feed entries. |

## Security boundaries

### People and API tokens

- The management API (`/api/v1`), the change feed, the export, `/metrics`
  and TerraLink accept a browser session or an API token.
- **Sessions** are cookies (`cirrus_session`), stored as keyed digests.
  Unsafe requests must come from the external URL and carry the CSRF
  token. Passwords are hashed; sign-in, two-factor codes and recovery
  codes are throttled per account and per network.
- **API tokens** (`cirrus_at_…`) are stored as keyed digests. A token's
  permissions are capped by what its owner holds at the time of each
  request. An administrator's password or two-factor reset, disabling and
  deleting an account
  [revoke its tokens](integrations.md#revocation-by-an-administrator) in the
  same transaction.
- **Changes** confirm the caller again in the transaction that writes
  (`store.Store.Tx`): the session or token, the account and the permissions
  the operation requires. The context of a write says whose it is: a caller's,
  Cirrus's own work (`store.System`), or one that follows from a change already
  stored (`store.Unconfirmed`); any other context writes nothing. See
  [access while a request runs](integrations.md#access-while-a-request-runs).
- **Authorization.** Every operation is checked against one permission
  (or only a signed-in caller), and the change feed shows only resource
  types the caller may read. Roles are in
  [installation](installation.md#the-first-administrator).
- **Open change streams** (`internal/app/streams.go`) follow the caller's
  roles and close with the session or token. A stream remembers the roles it
  read from the database. Whatever changes the roles or the state of an account
  writes a `user` entry to the change feed in the same transaction, so the
  stream reads them again when it reaches one of its caller's own account,
  before it decides about that entry and those after it. New code that changes
  roles must record the change too. If the roles cannot be read, the stream
  closes before the change it could not decide about, and the client resumes
  there.
- **TerraLink** also needs `terralink:manage`, which only administrators
  hold, so an ordinary token cannot change configuration through
  Terraform.

### MCP clients

- MCP clients are not people. Their tokens (`cirrus_mcp_…`) live in
  separate tables (`mcp_auth_*`), are digested with a separate key, and
  hold no RBAC permissions.
- An MCP token reaches only `/mcp` and `/agent/v1`. The management API
  refuses it, and the agent API refuses API tokens and sessions.
- Every agent operation reads. A client sees only its granted locations;
  a location it may not see answers exactly like one that does not exist.
  Coordinates are disclosed no more precisely than both the client's level
  and the location's privacy allow, and history no further back than the
  client's limit.
- Requests are rate limited per client and logged without answer bodies.
- An open MCP subscription ends with its token or client, checked every 30
  seconds (`internal/app/listen.go`).
- Provider texts (place names, warning texts) are returned as data, with a
  notice that they are not instructions.

### SSRF guard

Provider endpoints and webhook URLs can be set by people with the right
permissions, so outbound requests go through go-x `netpolicy`:

- only `https`, unless the network settings allow `http`;
- only publicly routable addresses: loopback, private (RFC 1918, IPv6
  unique local), link-local (including cloud metadata), shared (CGNAT),
  unspecified, multicast, reserved and documentation ranges are refused,
  also when disguised as IPv4-mapped, NAT64 or 6to4 addresses;
- exceptions only for ranges listed in **Settings → Network →
  `allowed_networks`**;
- the address is checked at connect time, after DNS resolution, so a name
  that resolves to an internal address is refused;
- no proxy, no redirects, TLS 1.2 or later.

`internal/fetch` applies this to providers (with response size limits,
and errors that never include the query string, where API keys travel);
`internal/publish` applies it to webhooks, at save time and at every
delivery.

### Secrets at rest

The master key (see [configuration](configuration.md#master-key)) wraps a
separate key per purpose, stored in the database:

| Purpose | Protects |
|---|---|
| `secret` | Provider API keys, webhook signing secrets, Pulse credentials (sealed) |
| `session` | Session digests |
| `api-token` | API token digests |
| `mcp-token` | MCP token digests |
| `totp` | Two-factor secrets and OIDC state (sealed) |
| `recovery` | Recovery code digests |
| `audit` | The audit chain |

Sealed values are bound to what they belong to (a webhook's secret to that
webhook), so one cannot be moved to another row. Secrets are write-only in
the API and in TerraLink: they are never returned, only whether one is
stored and its last characters.

### Audit log

Every change made through the API, TerraLink or the command line records
who made it (person, MCP client, or Cirrus itself) in a hash-chained audit log.
For a person, `actor.via` says which credential was used, `session` or
`token`, and `actor.run` is that session's or API token's ID. Entries written
by version 0.3.0 and earlier name a token as `token <id>` in `actor.via`.
Cirrus's own work is recorded under the name of the part that did it, such as
`collector`, `rules` or `retention`.

A change refused because its caller may not make it any more has the outcome
`denied` and the reason `access_ended` (session, token, account or MCP client)
or `permission_removed`. A refused change of one's own account has the outcome
`failure` and the reason `account_changed`.

`POST /api/v1/audit-events/verify` checks the chain for tampering.
Retention cuts the chain from its oldest end, so what remains still
verifies.

## Extension points

- **Providers.** A new weather service is a new adapter package under
  `internal/provider`, appended to `builtin.Adapters()`. Scheduling,
  storage, source selection, the API, MCP tools and the web interface work
  from what the adapter declares. See [providers](providers.md#adding-a-provider).
- **MCP tools** are generated from the agent API's OpenAPI document. A new
  operation in `internal/agentapi` becomes a tool.
- **Management API.** A new operation is declared with `httpapi.Add` and
  one permission; `make gen` regenerates `api/openapi.yaml` and the web
  interface's types.
- **Events.** Event types are listed in `publish.Types`; a new one is
  emitted with `Publisher.Emit` inside the transaction of its cause.
