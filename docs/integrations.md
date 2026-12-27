# Integrations

Cirrus offers these interfaces to other software:

| Interface | Path | For | Credentials |
|---|---|---|---|
| [Management API](#management-api) | `/api/v1` | The web interface, scripts, automation | Session cookie, or an API token |
| [Change feed](#change-feed) | `/api/v1/changes` | Live updates of what changed | Session cookie, or an API token |
| [Export](#export) | `/api/v1/locations/{id}/export` | History as CSV or JSON | Session cookie, or an API token |
| [TerraLink](terralink.md) | `/terralink`, `/.well-known/terralink` | Terraform | An API token with `terralink:manage` |
| [MCP](mcp.md) | `/mcp` | AI agents | An MCP client token |
| Agent API | `/agent/v1` | Agents without MCP | An MCP client token |
| [Pulse](pulse.md) | outbound NATS | Event consumers on the bus | Pulse credentials |
| [Webhooks](#webhooks) | outbound HTTP | Event consumers over HTTP | A signing secret per webhook |
| [Metrics](#metrics) | `/metrics` | Prometheus | An API token with `settings:read` |
| [Health](#health) | `/healthz`, `/readyz` | Orchestrators, load balancers | none |

People and MCP clients are kept apart. An MCP token is refused by the
management API, the change feed, the export and TerraLink. An API token is
refused by `/mcp` and `/agent/v1`.

## Management API

The management API is a JSON API under `/api/v1`. The web interface uses
nothing else.

- **Reference.** The OpenAPI 3.1 document is served at
  `/api/v1/openapi.json` and `/api/v1/openapi.yaml`, without sign-in. The
  same document is committed as [`api/openapi.yaml`](../api/openapi.yaml);
  `cirrus openapi` prints it, and `make gen` regenerates it after an API
  change.
- **Permissions.** An operation needs one permission, named in its
  description (for example `Requires weather:read`); a few, such as
  `/version`, need only a signed-in caller. Roles grant permissions: see
  [installation](installation.md#the-first-administrator).
- **Errors** are RFC 9457 `application/problem+json` documents with a
  `code` (`unauthenticated`, `forbidden`, `validation_failed`, `not_found`,
  `conflict` and so on). Validation errors list the fields in `errors`.
- **Concurrency.** Changing a versioned resource (`PUT` of a location,
  rule, webhook, settings section and others) needs `If-Match` with the
  ETag from its `GET`. A stale ETag answers `412`, a missing one `428`.
  `If-Match: *` skips the check.
- **Request bodies** are limited to 4 MiB.

Main groups of operations:

| Paths | What |
|---|---|
| `/providers`, `/provider-types` | Provider instances, their sites, checks; the adapters available |
| `/locations`, `/places` | Locations, their bindings and sources; place search |
| `/locations/{id}/current`, `/forecast`, `/compare`, `/history`, `/statistics`, `/accuracy`, `/snapshots`, `/forecast-at`, `/air`, `/sun` | Weather of a location |
| `/jobs`, `/backfills` | Collection jobs and backfills |
| `/alerts` | Official warnings |
| `/rules`, `/rule-states`, `/rule-history` | Rules, their states and history; `/rules/test` evaluates without storing or publishing |
| `/mcp-clients`, `/mcp-requests`, `/mcp-tools` | MCP clients, their tokens and the request log |
| `/webhooks`, `/webhook-deliveries`, `/publishing/...` | Webhooks, deliveries, Pulse status and the published events |
| `/settings/...`, `/preferences` | [Runtime settings](configuration.md#runtime-settings) and display preferences |
| `/users`, `/audit-events` | Users and the audit log |
| `/health`, `/version`, `/metrics` | Health with details, version, and the list of weather metrics Cirrus knows |

### Authentication

There are two ways to call the API.

**Browser session.** The web interface signs in through the endpoints
under `/api/v1/auth` (`POST /api/v1/auth/login`, `GET /api/v1/auth/me` and
so on). The session is the `cirrus_session` cookie. It lasts at most 30
days and ends after 7 days without use.

For requests with the session cookie:

- every unsafe request (anything but `GET` and `HEAD`) must come from the
  [external URL](configuration.md#external-url), checked with the `Origin`
  or `Sec-Fetch-Site` header;
- every unsafe request also needs the `X-CSRF-Token` header, whose value
  `GET /api/v1/auth/me` returns as `csrf_token`. The token changes when the
  session does.

A request that fails either check gets `403` with the code `csrf_failed`.

**API token.** Send `Authorization: Bearer cirrus_at_…`. No cookies, no
origin check and no CSRF token are involved. A request with a bearer
`Authorization` header is checked as a token request only, whatever cookie it
carries. `Bearer` without a token is answered with `401`, also on operations
that need no sign-in. An `Authorization` header of another scheme, such as
`Basic` added by a proxy, is ignored: the session cookie counts as usual.

### Access while a request runs

A change is stored only while its caller may make it. The permission is checked
when the request arrives, and the session or token, the account and the
permission are confirmed again in the transaction that writes. This holds for
the management API, for [TerraLink](terralink.md) and for what an [MCP
client's question](mcp.md#security-notes) stores. A request that was let in can
therefore still be answered:

| Status | Code | When |
|---|---|---|
| `401` | `unauthenticated` | The session or token has ended, or the account is disabled. |
| `403` | `forbidden` | The caller no longer has a permission the change needs, through their roles or the token's permissions. |

Nothing of a refused change is stored, and the [audit
log](architecture.md#audit-log) records it as `denied`. Work that is stored in
several steps, such as refreshing a provider's stations, confirms the caller at
each step: the steps stored before stay.

### Sessions that end

- A new password set by an administrator, disabling the account and an
  administrator's two-factor reset end all sessions of the user and
  [revoke their API tokens](#revocation-by-an-administrator). This also
  applies to administrators who do it to their own account.
- A password change by the user keeps the current session, under a new cookie
  and CSRF token, and ends the others. If those cannot be ended, all sessions
  of the user end.
- [Unlinking a single sign-on identity](configuration.md#single-sign-on) ends
  the user's other sessions that signed in through that issuer.

A change of one's own account (password, two-factor, recovery codes, linked
identities, API tokens) is stored only while the session that asks for it is
still valid. A refused one is in the audit log with the outcome `failure` and
the reason `account_changed`.

### API tokens

A person creates API tokens for their own account. The web interface does
this through the token endpoints of the sign-in API:

| Endpoint | Does |
|---|---|
| `POST /api/v1/auth/tokens` `{name, permissions?, expires_in?}` | Issues a token. The raw token is in the answer once. Needs a session with a recent sign-in. |
| `GET /api/v1/auth/tokens` | The user's tokens, without their values. |
| `DELETE /api/v1/auth/tokens/{id}` | Revokes a token. |

- **Permissions.** `permissions` is a list such as
  `[{"object": "settings", "action": "read"}]`. Without it, the token gets
  the owner's permissions. A token never has more than its owner has
  *now*: demoting a user demotes their tokens.
- **Lifetime.** `expires_in` is in seconds. The default is 30 days and the
  maximum 365 days.
- **Storage.** Cirrus stores only a keyed digest of each token.

#### Revocation by an administrator

An administrator who sets a new password for a user, resets their two-factor
sign-in, disables the account or deletes it also revokes all of the user's API
tokens, permanently: enabling the account again brings none back, and scripts
and Terraform need a new token. This is stored together with the change, so if
a token cannot be revoked, nothing changes. The audit entry of the change has
the detail `tokens_revoked`, the number of tokens it revoked.

A password that people change themselves keeps their tokens, and so does a
change of roles or names. Tokens of an account that is disabled already are
revoked the next time the account is changed. [MCP client tokens](mcp.md) belong
to the client, not to a user, and are not affected.

Examples of tokens to make:

| Use | Permissions |
|---|---|
| Prometheus | `settings:read` |
| A script that reads weather | `weather:read` |
| Terraform | `terralink:manage` plus the permission of everything it manages (see [TerraLink](terralink.md#authentication)) |

## Webhooks

A webhook sends events to an HTTP endpoint as they happen. The events are
the same as on Pulse; their names, payloads and guarantees are in the
[event model](event-model.md).

Webhooks are managed under the webhooks page, through the API
(`/api/v1/webhooks`, permission `publishing:manage` to change and
`publishing:read` to read) or with [Terraform](terralink.md#tl_cirrus_webhook).

### Settings

| Field | Default | Meaning |
|---|---|---|
| `name` | | Required, 1 to 100 characters. |
| `slug` | from the name | Lowercase letters, digits, `-` or `_`. |
| `url` | | Required. An `http` or `https` URL without user information. See [Network rules](#network-rules). |
| `enabled` | | Required in the API. A disabled webhook gets no new deliveries. |
| `event_types` | all | Event names or patterns, such as `alert.*` or `rule.triggered`. |
| `locations` | all | Location slugs. |
| `timeout_s` | 10 | Seconds to wait for the endpoint, 1 to 60. |
| `max_attempts` | 8 | Attempts before a delivery is given up, 1 to 20. |

**Event type filters.**

- A filter is a name such as `rule.triggered`, or a pattern with `*`
  (any characters) and `?` (one character), such as `alert.*` or
  `weather.precipitation_*`.
- A webhook receives an event if any filter matches its name.
- Every filter must match at least one event type, or the webhook is
  refused: `event.*` is an error, not a filter that never fires.
- No filters means every event except `webhook.test`.

**Location filters.**

- A webhook with locations receives only events of those locations. A
  former slug of a location (an alias after a rename) matches too.
- Provider events (`provider.failing`, `provider.recovered`) belong to no
  location, so they reach only webhooks without locations.
- No locations means every location, and events of no location.

**The secret.** Creating a webhook returns its signing secret
(`whsec_…`) once. Cirrus stores it sealed with the master key and shows
only its last four characters (`secret_hint`) afterwards.
`POST /api/v1/webhooks/{id}/rotate-secret` replaces it and returns the new
one once; the old secret stops working at once.

### Delivery

Each event that matches a webhook becomes a **delivery**, written in the
same transaction as the change that caused the event. A worker sends due
deliveries every 5 seconds, and at once after a commit that queued one.

The request:

```http
POST /cirrus HTTP/1.1
Host: hooks.example.com
Content-Type: application/json
User-Agent: Cirrus-Webhooks
Cirrus-Event-Id: pev_01JG…
Cirrus-Event-Type: rule.triggered
Cirrus-Delivery-Id: whd_01JG…
Cirrus-Signature: t=1797847369,v1=d4165d3aaca834d24278dfea7fef9620571809b7089d9416d91acbd298d592ab

{"id":"pev_01JG…","source":"cirrus","type":"cirrus.rule.triggered.v1","subject":"evt.cirrus.rule.triggered.home","time":"2026-12-21T14:05:00Z","specversion":"1.0","data":{…}}
```

| Header | Value |
|---|---|
| `Cirrus-Event-Id` | The event's ID (`pev_…`). The same for every webhook and every retry: deduplicate on it. |
| `Cirrus-Event-Type` | The event's name, such as `rule.triggered` (not the CloudEvents type). |
| `Cirrus-Delivery-Id` | The delivery's ID (`whd_…`): one per event and webhook, the same across retries. |
| `Cirrus-Signature` | `t=<unix seconds>,v1=<hex>`, where the hex is the HMAC-SHA256 of `<t>.<body>` with the webhook's secret. `t` is the time of this attempt. |

The body is the [envelope](event-model.md#envelope). Its `subject` is the
Pulse subject of the event, built with the configured prefix, even when
Pulse is off.

**Success** is any `2xx` answer. Anything else, a timeout or a network
error is a failure. Redirects are not followed, so a `3xx` is a failure.
The response body is read (up to 64 KiB) and discarded.

**Retries.** After a failed attempt, the delivery waits
`15 s × 2^attempts`, at most 6 hours, and tries again:

| After attempt | Next attempt in |
|---|---|
| 1 | 30 s |
| 2 | 1 min |
| 3 | 2 min |
| 4 | 4 min |
| 5 | 8 min |
| 6 | 16 min |
| 7 | 32 min |
| 8 | 64 min |
| 9 and later | doubling, up to 6 h |

When the attempts reach `max_attempts` (8 by default, so about an hour of
retries), the delivery is `dead`. A delivery whose webhook was disabled
after it was queued becomes `dead` without being sent.

**Statuses.** A delivery is `pending`, `failed` (will retry), `succeeded`
or `dead`. Each records its attempts, the last HTTP status, the duration
and the last error. The webhook shows `last_status` (`ok` or `failing`)
and the time of its last delivery.

**Redelivery.** `POST /api/v1/webhook-deliveries/{id}/redeliver` resets a
delivery (of any status) to `pending` with no attempts, sends it at once,
and returns the result. The body is the stored one, so `Cirrus-Event-Id`
and the payload are the same as the first time; the signature is new.

**Testing.** `POST /api/v1/webhooks/{id}/test` sends a `webhook.test`
event to that webhook only, at once, and returns the delivery. Its body is
an envelope of type `cirrus.webhook.test.v1` whose `data` has `webhook`
(the slug) and `message`. It is never sent to Pulse and never matched by
filters.

**History.** `GET /api/v1/webhooks/{id}/deliveries` lists the latest 100
deliveries. Finished deliveries are deleted after
**Settings → Retention → `deliveries_days`** (30 by default).

### Network rules

Webhook URLs go through the same guard as provider endpoints (see
[SSRF guard](architecture.md#ssrf-guard)):

- Only `https` is allowed, unless **Settings → Network → `allow_http`** is
  on.
- Only public addresses are allowed. Loopback, private, link-local
  (including cloud metadata addresses), shared and other special ranges
  are refused, unless the range is listed in
  **Settings → Network → `allowed_networks`**.
- The URL is checked when the webhook is saved, and every address is
  checked again when Cirrus connects, after DNS resolution. A host name
  that resolves to a refused address fails at delivery.

A self-hosted receiver on `http://10.0.0.5:8080` therefore needs
`allowed_networks: ["10.0.0.0/8"]` (or a narrower range) and `allow_http`.

### Verifying the signature

A receiver should:

1. read the raw body before parsing it;
2. check `Cirrus-Signature` with the webhook's secret, the whole string
   including `whsec_`, as the HMAC key;
3. refuse timestamps more than a few minutes from its own clock (five
   minutes is a sensible tolerance);
4. answer `2xx` quickly and do slow work afterwards;
5. ignore an event whose `Cirrus-Event-Id` it has seen before.

**Go:**

```go
package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Verify checks a Cirrus-Signature header against the raw request body.
func Verify(secret, header string, body []byte, now time.Time, tolerance time.Duration) error {
	var ts, sig string
	for _, part := range strings.Split(header, ",") {
		k, v, _ := strings.Cut(strings.TrimSpace(part), "=")
		switch k {
		case "t":
			ts = v
		case "v1":
			sig = v
		}
	}
	sec, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || sig == "" {
		return errors.New("malformed Cirrus-Signature header")
	}
	if d := now.Sub(time.Unix(sec, 0)); d > tolerance || d < -tolerance {
		return errors.New("timestamp outside the tolerance")
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	if !hmac.Equal([]byte(hex.EncodeToString(mac.Sum(nil))), []byte(sig)) {
		return errors.New("signature does not match")
	}
	return nil
}
```

In a handler:

```go
func handle(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "unreadable body", http.StatusBadRequest)
		return
	}
	if err := webhook.Verify(secret, r.Header.Get("Cirrus-Signature"), body, time.Now(), 5*time.Minute); err != nil {
		http.Error(w, "bad signature", http.StatusUnauthorized)
		return
	}
	// Deduplicate on r.Header.Get("Cirrus-Event-Id"), then queue the work.
	w.WriteHeader(http.StatusNoContent)
}
```

**Python:**

```python
import hashlib
import hmac
import time


def verify(secret: str, header: str, body: bytes, tolerance: int = 300) -> bool:
    """Check a Cirrus-Signature header against the raw request body."""
    fields = {}
    for part in header.split(","):
        key, _, value = part.strip().partition("=")
        fields[key] = value
    ts, sig = fields.get("t", ""), fields.get("v1", "")
    if not ts.isdigit() or not sig:
        return False
    if abs(time.time() - int(ts)) > tolerance:
        return False
    expected = hmac.new(secret.encode(), ts.encode() + b"." + body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(expected, sig)
```

Pass the body bytes exactly as received: re-encoding parsed JSON changes
them and the signature no longer matches.

## Change feed

`GET /api/v1/changes` is a Server-Sent Events stream of what changed in
Cirrus. The web interface uses it to refresh what it shows. It needs a
session or an API token.

Each change names a resource, not its content; read the resource through
the API to see it:

```
event: change
id: 5
data: {"seq":5,"at":1797847369620,"type":"settings","id":"network","action":"updated"}
```

| Field | Meaning |
|---|---|
| `seq` | Position in the feed, strictly increasing. Also the SSE `id`. |
| `at` | Time of the change, Unix milliseconds. |
| `type` | Resource type, such as `location`, `provider`, `rule`, `rule_state`, `weather_alert`, `weather` (new data for a location), `backfill`, `webhook`, `published_event`, `mcp_client`, `settings` or `user`. |
| `id` | Resource ID (the section name for `settings`). |
| `action` | `created`, `updated` or `deleted`. |
| `version` | The resource's version after the change, when it has one. |

- **Position.** `?after=<seq>` (or the `Last-Event-ID` header, which
  browsers send on reconnect) replays every retained change after it, then
  follows live. With `?live=1` and no position, the stream sends a
  `position` event with the newest `seq` and then only new changes.
- **Gaps.** When the position is older than the oldest retained change,
  the stream sends a `gap` event (`{"after":N,"oldest":M}`). Re-read what
  you cache. The feed keeps the latest 50,000 changes.
- **Visibility.** A caller sees only changes of resource types it may
  read: for example `webhook` needs `publishing:read`, `user` needs
  `users:manage`. An open stream follows the caller's roles, and an API
  token hears no more than its permissions. New roles count for every change
  made after them; a stream that is behind may still name changes made before
  a role was removed.
- **End.** The connection closes, without a last event, when:
  - the session ends: at once after a sign-out or a revocation, otherwise
    within 30 seconds. A password change gives the session a new cookie and
    closes its streams too;
  - the API token is revoked or expires, or its owner is disabled: within 30
    seconds;
  - the caller's roles cannot be read;
  - Cirrus shuts down.

  Reconnect with the last `seq` you received, waiting longer after each
  failure. A session or token that is no longer valid is answered `401`. The
  web interface does this by itself, and shows the sign-in page when the
  session is over.

## Export

`GET /api/v1/locations/{id}/export` downloads a location's history
(permission `weather:read`). `{id}` is the location's ID or slug.

| Parameter | Default | Meaning |
|---|---|---|
| `from`, `to` | the last 7 local days, today included | Local dates, `YYYY-MM-DD`, in the location's time zone. |
| `resolution` | `daily` | `daily` (daily summaries) or `hourly` (observations). An hourly export covers at most 366 days. |
| `format` | `csv` | `csv` or `json`. |
| `units` | the display units | `metric`, `imperial` or `canonical`. |
| `metrics` | all present | Comma-separated metric names, such as `temperature,precipitation`. |
| `provider` | by preference | Slug of one provider instance. |

The file is named `<slug>-<resolution>-<from>-<to>.<format>`.

- **CSV columns:** `time` (RFC 3339 in the location's zone) or `date`,
  then `provider`, `classification`, `station` and `condition`, then
  `coverage` for daily rows, then one column per metric with its unit,
  such as `temperature (°C)`.
- **Missing values** are empty cells in CSV and absent keys in JSON, never
  zero.
- **Attribution.** The CSV ends with one comment line (`# …`) per source
  used, with its attribution. Keep it when you share the data; see
  [data licensing](data-licensing.md).
- **JSON** is the same document `GET /api/v1/locations/{id}/history`
  returns.

```sh
curl -H "Authorization: Bearer $CIRRUS_TOKEN" -OJ \
  "https://cirrus.example.com/api/v1/locations/vilnius/export?from=2026-11-01&to=2026-11-30&format=csv"
```

## Metrics

`GET /metrics` serves Prometheus metrics. It needs `settings:read`: use an
API token with only that permission.

```yaml
scrape_configs:
  - job_name: cirrus
    scheme: https
    authorization:
      credentials_file: /etc/prometheus/cirrus-token
    static_configs:
      - targets: ["cirrus.example.com"]
```

API tokens expire (30 days by default, at most 365): renew the token
before it does.

Cirrus reads these from the database at each scrape:

| Metric | Labels | Meaning |
|---|---|---|
| `cirrus_providers` | `health` | Provider instances by health. |
| `cirrus_collection_jobs` | `capability`, `outcome` | Collection jobs by capability and last outcome (`pending` before the first run). |
| `cirrus_collection_jobs_failing` | `provider` | Collection jobs whose last attempts failed, by provider. |
| `cirrus_collection_data_age_seconds` | `provider`, `capability` | Age of the newest data collected. |
| `cirrus_weather_alerts_in_force` | `severity` | Official warnings upcoming or active. |
| `cirrus_weather_rule_states` | `state` | Rule states across locations. |
| `cirrus_webhook_deliveries` | `status` | Webhook deliveries by status. |
| `cirrus_mcp_requests_last_hour` | `outcome` | MCP and agent API calls in the last hour. |
| `cirrus_pulse_outbox_pending` | | Events waiting in the outbox for Pulse. |
| `cirrus_locations` | `kind` | Active locations by kind (`saved`, `temporary`). |

A labelled metric has no series until there is a row to count. Besides
these, the endpoint has HTTP request metrics
(`cirrus_http_requests_total`, `cirrus_http_request_duration_seconds`,
`cirrus_http_requests_in_flight`), the database size
(`cirrus_store_db_bytes`, `cirrus_store_wal_bytes`), `cirrus_build_info`
and `cirrus_ready`.

Useful alerts: `cirrus_collection_jobs_failing > 0` for an hour,
`cirrus_collection_data_age_seconds` well above a capability's interval,
`cirrus_webhook_deliveries{status="dead"}` increasing, and
`cirrus_pulse_outbox_pending` growing.

## Health

| Endpoint | Credentials | Answers |
|---|---|---|
| `GET /healthz` | none | `200 {"status":"ok"}` whenever the process serves HTTP. Runs no checks. Use it for liveness. |
| `GET /readyz` | none | The checks below, without details. `200` when ready or degraded, `503` when a required check fails or the server is starting or stopping. Use it for readiness. |
| `GET /api/v1/health` | `settings:read` | The same checks with their details. |

| Check | Required | Fails or degrades when |
|---|---|---|
| `database` | yes | The database does not answer. |
| `data` | yes | The data directory is not writable (a full disk only degrades). |
| `disk` | no | Free space is below 512 MiB or 2 % of the filesystem, whichever is larger. |
| `pulse` | no | Pulse publishing is on and the connection is in the error state. Weather works without Pulse; events wait in the outbox. |

`cirrus healthcheck` requests `/readyz` on the port of
`CIRRUS_HTTP_LISTEN` (8090 when unset) and exits non-zero unless it
answers `2xx`. The container image uses it as its health check.
