# Configuration

Cirrus has two kinds of configuration:

- **Bootstrap configuration** is what the server needs before it can open
  its database: where to listen, where the data lives, the master key, the
  first administrator and single sign-on. It comes from a YAML file,
  environment variables and command-line flags, and is read once at start.
- **Runtime settings** are everything else: the service name, units,
  collection, retention, the network rules and Pulse. They are stored in
  the database and changed in the web interface, through the API
  (`/api/v1/settings/<section>`) or with [Terraform](terralink.md).
  Changes take effect without a restart.

Providers, locations, rules, MCP clients, webhooks and users are not
configuration either: they are managed in the web interface, the
[API](integrations.md#management-api) and Terraform.

## Bootstrap configuration

### Sources and precedence

Each layer overrides the one before it:

1. the defaults in the table below;
2. the YAML file;
3. environment variables starting with `CIRRUS_`;
4. command-line flags, such as `cirrus serve -http.listen 0.0.0.0:8090`.

The file is `cirrus.yaml` in the working directory, if it exists. Name
another with `-config <file>` or `CIRRUS_CONFIG=<file>`; a file named that
way must exist. The file is read strictly: an unknown key, a duplicate key
or a value of the wrong type stops the server with an error.

- **Environment variables** are the key in upper case, with dots and
  nesting replaced by `_`: `http.external_url` is
  `CIRRUS_HTTP_EXTERNAL_URL`. An unknown `CIRRUS_` variable is logged as a
  warning and otherwise ignored.
- **Lists** (`trusted_proxies`, `scopes`, `email_domains`, `groups`) are
  comma-separated in environment variables and flags:
  `CIRRUS_HTTP_TRUSTED_PROXIES=10.0.0.0/8,192.168.1.10`.
- **Secrets** (`secrets.master_key`, `bootstrap.password`,
  `oidc.client_secret`) are never printed. They can be set:
  - from the variable itself, such as `CIRRUS_BOOTSTRAP_PASSWORD`;
  - from a file named by the `_FILE` variable, such as
    `CIRRUS_BOOTSTRAP_PASSWORD_FILE=/run/secrets/cirrus_password`;
  - from a reference, `file:<path>` or `env:<NAME>`.

  The YAML file accepts only references, so a secret is never written in
  it. Flags cannot set secrets.

Two commands print the reference from the code itself:

```sh
cirrus config        # an example cirrus.yaml with every key, its default and its meaning
cirrus config -env   # the environment variables as a table
```

### Reference

| Key | Environment variable | Default | Meaning |
|---|---|---|---|
| `http.listen` | `CIRRUS_HTTP_LISTEN` | `127.0.0.1:8090` | Address to listen on. The container image sets `0.0.0.0:8090`. |
| `http.external_url` | `CIRRUS_HTTP_EXTERNAL_URL` | `http://` and the listen address | The origin browsers, MCP clients and OAuth callbacks use, such as `https://cirrus.example.com`. See [External URL](#external-url). |
| `http.trusted_proxies` | `CIRRUS_HTTP_TRUSTED_PROXIES` | none | Addresses or prefixes of reverse proxies whose `X-Forwarded-For` is believed. |
| `http.tls_cert` | `CIRRUS_HTTP_TLS_CERT` | none | PEM certificate file. Enables HTTPS together with `tls_key`. |
| `http.tls_key` | `CIRRUS_HTTP_TLS_KEY` | none | PEM private key file. |
| `data.dir` | `CIRRUS_DATA_DIR` | `data` | Directory of the database, the generated master key and snapshots. The container image sets `/data`. |
| `data.database` | `CIRRUS_DATA_DATABASE` | `cirrus.db` in `data.dir` | The SQLite file. |
| `secrets.master_key` | `CIRRUS_SECRETS_MASTER_KEY`, `CIRRUS_SECRETS_MASTER_KEY_FILE` | the file `master.key` in `data.dir`, created on first start | Base64 key of 32 bytes that encrypts stored secrets. See [Master key](#master-key). |
| `log.level` | `CIRRUS_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `log.format` | `CIRRUS_LOG_FORMAT` | `json` | `json` or `text`. |
| `bootstrap.username` | `CIRRUS_BOOTSTRAP_USERNAME` | `admin` | Name of the first administrator. |
| `bootstrap.password` | `CIRRUS_BOOTSTRAP_PASSWORD`, `CIRRUS_BOOTSTRAP_PASSWORD_FILE` | none | Password of the first administrator. Used only while no user exists. |
| `oidc.issuer` | `CIRRUS_OIDC_ISSUER` | none | Issuer URL of the identity provider. Empty: no single sign-on. |
| `oidc.client_id` | `CIRRUS_OIDC_CLIENT_ID` | none | Client ID registered at the identity provider. Required with `issuer`. |
| `oidc.client_secret` | `CIRRUS_OIDC_CLIENT_SECRET`, `CIRRUS_OIDC_CLIENT_SECRET_FILE` | none | Client secret. Empty for a public client. |
| `oidc.label` | `CIRRUS_OIDC_LABEL` | `Single sign-on` | Text of the sign-in button. |
| `oidc.scopes` | `CIRRUS_OIDC_SCOPES` | `email` and `profile` | Scopes to request besides `openid`. |
| `oidc.create_users` | `CIRRUS_OIDC_CREATE_USERS` | `false` | Create a viewer account at a first sign-in. Off: only identities already linked to a user can sign in; see [Single sign-on](#single-sign-on). |
| `oidc.email_domains` | `CIRRUS_OIDC_EMAIL_DOMAINS` | none | With `create_users`: only verified addresses in these domains get an account. |
| `oidc.groups` | `CIRRUS_OIDC_GROUPS` | none | With `create_users`: only members of one of these groups get an account. |

The server refuses to start when:

- `http.external_url` is not an `http` or `https` origin (a path is not
  allowed);
- `oidc.issuer` is set without `oidc.client_id`;
- only one of `http.tls_cert` and `http.tls_key` is set.

### External URL

`http.external_url` must be the address people type in the browser.

- The sign-in API refuses unsafe requests (anything but `GET` and `HEAD`)
  that do not come from this origin, checked with the `Origin` or
  `Sec-Fetch-Site` header. Behind a reverse proxy, a wrong value makes
  every sign-in and change fail with `403 csrf_failed`.
- The session cookie is `Secure` when the URL starts with `https://`.
- Pages opened on `localhost` or `127.0.0.1` also pass the origin check
  when the external URL is one of those loopback names.
- The single sign-on callback is
  `<external_url>/api/v1/auth/sso/sso/callback`. Register it at the
  identity provider.

### Single sign-on

An identity is the pair of issuer and subject. Cirrus never matches an
account by e-mail address.

- **Linking an existing user.** The user signs in with a password, opens
  Settings → Authentication → Single sign-on and chooses
  **Link <label>** (the label is `oidc.label`). The identity provider asks
  them to sign in again, and Cirrus links that identity to the account they
  are signed in as. When the account has two-factor authentication, the session
  that links must have passed the second factor. After that, the sign-in page's
  single sign-on button opens the same account. **Unlink** in the same place
  removes the link. The user's other sessions that signed in through the same
  issuer end too; the current session stays.
- **Only the user can link.** The flow needs the user's own fresh sign-in at
  the identity provider, so an administrator cannot link an identity to
  someone else's account. An account without a password and without a linked
  identity has no way in: an administrator sets a password for it first
  (Settings → Users).
- **`oidc.create_users: false` (the default).** Only identities that are
  already linked can sign in. A person with an account at the identity
  provider but no linked Cirrus user is refused ("This account has no access
  to Cirrus").
- **`oidc.create_users: true`.** A first sign-in with an unlinked identity
  creates a new viewer account, never a link to an existing one.
- **The last way to sign in stays.** An account without a password cannot
  unlink its only identity; set a password or link another identity first.

### Data directory

| Path | What |
|---|---|
| `<data.dir>/cirrus.db` | The database (unless `data.database` names another file), with its `-wal` and `-shm` files. |
| `<database>.lock` | A lock file. A second process that opens the same database fails instead of sharing it. |
| `<data.dir>/master.key` | The generated master key, when `secrets.master_key` is not set. |
| `snapshots/` next to the database | Copies of the database taken before each migration; the newest 3 are kept. |

The directory is created on first start. The readiness check fails when it
is not writable, and reports a degraded state when less than 512 MiB (or
2 % of the filesystem, whichever is larger) is free.

### Master key

The master key encrypts the keys that seal provider API keys, webhook
secrets, Pulse credentials and two-factor secrets, and that digest
sessions, API tokens and MCP tokens.

- Without `secrets.master_key`, Cirrus creates `master.key` in the data
  directory on first start and logs a warning to back it up. On every
  later start it logs that the key is kept next to the data it protects.
- To keep the key apart from the data, set `secrets.master_key` (best from
  a file, `CIRRUS_SECRETS_MASTER_KEY_FILE`). To move an existing
  installation, use the content of its `master.key`: a different key does
  not open the database.
- A new key can be made with `openssl rand -base64 32`.

Cirrus refuses to start with a key that did not create the stored keys.
What a lost key costs is described in
[backup and restore](backup-restore.md#without-the-master-key).

### First administrator

While no user exists, Cirrus creates an administrator named
`bootstrap.username` with `bootstrap.password` at start. Without a
password it logs `no user exists; set bootstrap.password or run: cirrus
create-admin` and serves without any account. Once a user exists the
bootstrap values are ignored, so they can be removed. See
[installation](installation.md#first-start).

## Runtime settings

Settings are grouped in sections. Each is one document, read with
`GET /api/v1/settings/<section>` and replaced with
`PUT /api/v1/settings/<section>`. A `PUT` needs the `If-Match` header with
the ETag of the `GET` (or `*`), and replaces the whole section: fields left
out take their defaults.

| Section | Read permission | Change permission | Applied |
|---|---|---|---|
| `general` | `settings:read` | `settings:manage` | when next read; the contact at the next collection plan |
| `units` | `settings:read` | `settings:manage` | at once |
| `collection` | `settings:read` | `settings:manage` | at once (the collector plans again) |
| `retention` | `settings:read` | `settings:manage` | at the next retention run (every 10 minutes) |
| `network` | `settings:read` | `settings:manage` | at once (the collector plans again) |
| `pulse` | `publishing:read` | `publishing:manage` | at once (Pulse reconnects) |

### General

| Field | Default | Meaning |
|---|---|---|
| `service_name` | `Cirrus` | Name shown in the interface. Must not be empty. |
| `timezone` | the server's zone (`TZ`, else `/etc/localtime`, else `UTC`) | IANA zone used where a location has none, such as for the audit log. |
| `default_location` | none | Slug of the location shown first, and used by MCP tools when none is named. |
| `date_format` | `iso` | `iso` (2026-03-12), `eu` (12/03/2026) or `us` (03/12/2026). |
| `time_format` | `24h` | `24h` or `12h`. |
| `week_start` | `monday` | `monday`, `sunday` or `saturday`. |
| `contact` | none | Email address or URL sent in the User-Agent, so providers can reach the operator. MET Norway requires one. |

The User-Agent is `cirrus/<version> (+https://github.com/aurimasniekis/go-cirrus; <contact>)`.
It picks up a new contact when the collector next plans its jobs, which
happens at start and after a change to a location, a provider, the
collection settings or the network settings.

### Units

Cirrus stores canonical units (°C, m/s, mm, cm, hPa, m) and converts when
it answers.

| Field | Default | Meaning |
|---|---|---|
| `preset` | `metric` | `metric` (°C, m/s, mm, cm, hPa, km), `imperial` (°F, mph, in, inHg, mi), `canonical` (°C, m/s, mm, cm, hPa, m) or `custom`. |
| `temperature` | `celsius` | With `custom`: `celsius` or `fahrenheit`. |
| `wind_speed` | `ms` | With `custom`: `ms`, `kmh`, `mph` or `kn`. |
| `precipitation` | `mm` | With `custom`: `mm` or `in`. |
| `snow` | `cm` | With `custom`: `cm` or `in`. |
| `pressure` | `hpa` | With `custom`: `hpa`, `inhg` or `mmhg`. |
| `distance` | `km` | With `custom`: `m`, `km` or `mi`. |

With a preset other than `custom`, the unit fields are set from the preset.

### Collection

| Field | Default | Range | Meaning |
|---|---|---|---|
| `concurrency` | 4 | 1–32 | Requests to providers run at once. |
| `snapshot_spacing_minutes` | 180 | 15–1440 | Least time between kept forecast snapshots; a newer fetch within it replaces the latest. |
| `initial_backfill_days` | 7 | 0–366 | Days of past observations fetched when a location is added. |
| `auto_bind_stations` | `true` | | Choose the nearest station and forecast place for new locations. |
| `max_station_km` | 50 | 1–500 | Farthest station chosen automatically. |
| `temporary_hours` | 24 | 1–720 | How long a temporary location (made for an MCP client) is kept. |
| `alert_missing_minutes` | 30 | 5–1440 | How long a warning may be absent from its feed before it is treated as withdrawn. |

### Retention

A value of 0 keeps data forever, except where noted.

| Field | Default | Deletes |
|---|---|---|
| `observations_days` | 0 | Observations, daily summaries and nearby sensor readings older than this. |
| `snapshots_days` | 180 | Forecast snapshots. Forecast accuracy needs them. |
| `air_quality_days` | 90 | Air quality and pollen values. |
| `alerts_days` | 365 | Warnings that are no longer upcoming or active. |
| `rule_history_days` | 365 | Rule state changes. |
| `attempts_days` | 7 | Collection attempts (at least 1). |
| `audit_days` | 365 | Audit events, cut from the oldest end so the rest still verifies. |
| `deliveries_days` | 30 | Finished webhook deliveries (`succeeded`, `dead`), published events and relayed Pulse messages. |
| `requests_days` | 30 | The MCP request log. |
| `removed_locations_days` | 0 | Removed locations and their history, this many days after removal. 0 keeps them. |

A temporary location is deleted 7 days after it expired, whatever
`removed_locations_days` says.

### Network

The rules for outbound requests to provider endpoints and to webhooks.

| Field | Default | Meaning |
|---|---|---|
| `allowed_networks` | none | Private address ranges providers and webhooks may use, such as `10.0.0.0/8`. Public addresses are always allowed. |
| `allow_http` | `false` | Allow plain `http://` URLs. Use only on a trusted network. |

See [SSRF guard](architecture.md#ssrf-guard) for what is refused without
these.

### Pulse

| Field | Default | Meaning |
|---|---|---|
| `enabled` | `false` | Publish to Pulse. Off: events are still recorded and sent to webhooks. |
| `url` | `nats://127.0.0.1:4222` | NATS URL of Pulse: `nats`, `tls`, `ws` or `wss`, without a password. |
| `prefix` | `evt.cirrus` | Subject prefix: two or more lowercase tokens, no wildcards. |
| `weather_events` | `true` | Publish weather events. |
| `alert_events` | `true` | Publish warning events. |
| `rule_events` | `true` | Publish rule events. |
| `system_events` | `true` | Publish provider failures and recoveries. |
| `ca` | none | PEM certificate of Pulse's CA, when it is not publicly trusted. |
| `credentials` | none | Write-only. A NATS `.creds` file issued by Pulse. Leave out to keep the stored one. |
| `clear_credentials` | `false` | Write-only. Remove the stored credentials. |
| `has_credentials` | | Read-only. Credentials are stored. |

- Publishing cannot be enabled without credentials, stored before or given
  in the same change, and the stored credentials cannot be removed while
  publishing stays enabled. They must be a `.creds` file Pulse issued.
- The credentials are sealed with the master key and never returned.
- Changing the section (or testing the connection) makes events waiting in
  the outbox due at once.

See [Pulse](pulse.md).
