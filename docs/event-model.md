# Event model

Cirrus publishes what happens to the weather it watches. Events go to
[Pulse](pulse.md) (NATS JetStream) and to webhooks, and every published
event is listed under **MCP & Events → Events**. This page defines the
events, their subjects and payloads, and the guarantees that come with
them.

## Delivery

- **Transactional outbox.**
  - An event is written in the same database transaction as the change
    that caused it: a warning stored, a rule's state changed, a forecast
    saved.
  - If the change commits, the event exists. If the change rolls back,
    the event never does.
  - The outbox relay (go-x `outbox`) and the webhook worker then deliver
    events in the background.
- **At least once.**
  - A delivery can repeat after a timeout or a restart. Every event has
    a unique `id` (`pev_…`), so consumers deduplicate by it.
  - On Pulse, the id is also the JetStream message ID, so the server
    deduplicates within its window.
- **Order.** Events about one location are written in order. Consumers
  should still compare times rather than rely on arrival order across
  subjects.
- **Retention.** Undelivered Pulse messages wait in the outbox, which the
  health check reports, and expire after 7 days. Webhook deliveries retry
  with backoff up to the webhook's `max_attempts`, then become `dead`; they
  can be redelivered from the UI. Published events and deliveries are kept
  for **Settings → Retention → Deliveries**.
- **No event without a cause.**
  - An identical forecast re-fetched publishes nothing.
  - A condition that flickers is held for 30 minutes between change
    events.
  - The first sighting of a location only records a baseline.
  - A provider outage never "resolves" a rule.

## Subjects and types

| Name (webhook filter) | CloudEvents type | Pulse subject |
|---|---|---|
| `weather.conditions_changed` | `cirrus.weather.conditions_changed.v1` | `<prefix>.weather.conditions_changed.<location>` |
| `weather.precipitation_started` | `cirrus.weather.precipitation_started.v1` | `<prefix>.weather.precipitation_started.<location>` |
| `weather.precipitation_stopped` | `cirrus.weather.precipitation_stopped.v1` | `<prefix>.weather.precipitation_stopped.<location>` |
| `weather.forecast_updated` | `cirrus.weather.forecast_updated.v1` | `<prefix>.weather.forecast_updated.<location>` |
| `alert.issued` | `cirrus.alert.issued.v1` | `<prefix>.alert.issued.<location>` |
| `alert.updated` | `cirrus.alert.updated.v1` | `<prefix>.alert.updated.<location>` |
| `alert.ended` | `cirrus.alert.ended.v1` | `<prefix>.alert.ended.<location>` |
| `rule.triggered` | `cirrus.rule.triggered.v1` | `<prefix>.rule.triggered.<location>` |
| `rule.resolved` | `cirrus.rule.resolved.v1` | `<prefix>.rule.resolved.<location>` |
| `provider.failing` | `cirrus.provider.failing.v1` | `<prefix>.provider.failing.<provider>` |
| `provider.recovered` | `cirrus.provider.recovered.v1` | `<prefix>.provider.recovered.<provider>` |
| `webhook.test` | `cirrus.webhook.test.v1` | none (webhooks only) |

- **Subject parts.**
  - `<prefix>` is **Settings → Pulse → Prefix**, `evt.cirrus` by
    default.
  - `<location>` is the location's slug, and `<provider>` the provider
    instance's slug.
  - So a consumer subscribes to `evt.cirrus.rule.triggered.home` for one
    location, or to `evt.cirrus.alert.>` for every warning.
- **Pulse toggles.** Each domain has its own switch under Settings →
  Pulse:
  - weather events (conditions, precipitation, forecasts);
  - warning events;
  - rule events;
  - system events (providers).
  The toggles affect only Pulse. Webhooks choose events with their own
  filters.
- **API.** `GET /api/v1/publishing/event-types` returns this table.

## Envelope

- **On Pulse**, the message body is the event's `data`. The CloudEvents
  attributes go in NATS headers:
  - `Nats-Msg-Id` is the event id, which JetStream uses to deduplicate;
  - `ce-type`, `ce-source` and `ce-time` carry the type, source and time;
  - the NATS subject is the CloudEvents subject.
- **A webhook** receives the whole envelope:

  ```json
  {
    "id": "pev_01JG…",
    "source": "cirrus",
    "type": "cirrus.rule.triggered.v1",
    "subject": "evt.cirrus.rule.triggered.home",
    "time": "2026-12-21T14:05:00Z",
    "specversion": "1.0",
    "data": { … }
  }
  ```

- **Webhook headers.**
  - `Cirrus-Signature: t=<unix>,v1=<hex>`: an HMAC-SHA256 over
    `<t>.<body>` with the webhook's secret.
  - `Cirrus-Event-Id`, `Cirrus-Event-Type` (the name) and
    `Cirrus-Delivery-Id`.
  - Receivers should verify the signature and reject old timestamps;
    five minutes is a sensible tolerance. See [integrations](integrations.md#webhooks).

## Payloads

All values are in **canonical units**: °C, m/s, mm, cm, hPa and m. Times
are RFC 3339 UTC.

### Location

Every location-scoped event includes the location:

```json
"location": {
  "id": "loc_01…", "slug": "home", "name": "Home", "timezone": "Europe/Vilnius",
  "latitude": 54.69, "longitude": 25.28, "tags": ["family"]
}
```

The coordinates follow the location's privacy:

- exact coordinates for `exact`;
- rounded to 0.01° for `approximate`;
- absent for `private`.

### Weather

- **`weather.conditions_changed`**
  - Fields: `condition`, `condition_text`, `previous_condition`, `time`,
    and `values`.
  - `values` is a map from metric to `{value, unit, provider,
    classification, time, freshness}`.
- **`weather.precipitation_started` / `weather.precipitation_stopped`**
  - These carry the same fields.
  - Precipitation is decided by the measured or modeled amount (≥ 0.1 mm
    in the hour) when one is known, and by the condition otherwise.
- **`weather.forecast_updated`**
  - Fields: `provider`, `model`, `issued_at`, `retrieved_at`, `today`,
    `next_days` (the following three days), `next_hours` (twelve),
    `attribution`.
  - It is published only when the provider's forecast content changed.

### Warnings

`alert.*` events carry the warning **as issued**:

```json
{
  "location": { … },
  "id": "wal_01…", "identifier": "2.49.0.0.440.0.LT.…", "thread_id": "…",
  "status": "active", "previous_status": "upcoming",
  "event": "Strong wind", "severity": "moderate", "level": "yellow", "type": "wind",
  "headline": "…", "description": "…", "instruction": "…", "language": "lt-LT",
  "authority": "Lithuanian Hydrometeorological Service",
  "sent": "2026-12-21T06:12:00Z", "onset": "…", "expires": "…",
  "web": "https://meteoalarm.org/…", "provider": "meteoalarm",
  "attribution": "Warnings: EUMETNET – MeteoAlarm (meteoalarm.org) and the issuing national weather service",
  "notice": "<MeteoAlarm disclaimer>"
}
```

An event goes to each saved location the warning covers. The action
depends on the change:

| Change | Event |
|---|---|
| A new warning in force (or one that reappeared after being withdrawn) | `alert.issued` |
| Upcoming → active, or replaced by an update in its thread (`superseded`) | `alert.updated` |
| `expired`, `ended` (all-clear), `cancelled` (by the issuer) or `withdrawn` | `alert.ended`, with `status` saying which |

**A warning is not cancelled because it disappeared.**

- If the feed stops carrying a warning that is still in force, it stays
  in force through **Settings → Collection → Missing warning grace**
  (30 minutes by default).
- Only then does it end with `status: "withdrawn"`, which means the feed
  dropped it. Treat that differently from `cancelled`: for example, keep
  showing it until its expiry with a note.
- Consumers that act on warnings should forward `authority`, `sent`, the
  original text, `web` and `notice` together. MeteoAlarm's terms require
  it; see [data licensing](data-licensing.md#meteoalarm-eumetnet).

### Rules

`rule.triggered` / `rule.resolved` (only for rules with `publish` set):

```json
{
  "location": { … },
  "rule": "rain-soon", "rule_name": "Rain within two hours", "severity": "info",
  "state": "active", "previous_state": "pending",
  "conditions": [
    {"condition": "max forecast precipitation probability over the next 2 h ≥ 70 %",
     "met": true, "value": 85, "source": "met-norway"}
  ]
}
```

- **Unknown results.** `met` is `null` when the condition's data is
  missing, and `reason` says why.
- **Firing.** An event fires only on the transition into `active`
  (triggered) or out of it (resolved).
  - Repeated evaluations that do not change the state publish nothing.
  - Neither do unknown results (missing or expired data).
- **Testing.** Testing a rule (`POST /api/v1/rules/test`) never publishes.

### Providers

`provider.failing` / `provider.recovered` carry `provider` (the slug),
`name`, `health`, `previous_health` and `error`. The error is a short
message, never with credentials or request URLs.

## Consuming events

- **Foreman.** Subscribe a Foreman trigger to
  `evt.cirrus.rule.triggered.>`, and give the task an MCP connection to
  Cirrus to fetch details. See [Pulse](pulse.md#foreman).
- **Home automation.** Use a webhook filtered to `weather.precipitation_*`
  for one location, and verify the signature.
- **Dashboards.** Use the MCP tools or the API. Events are for changes,
  not state: on start-up, read the current state from the API first.
