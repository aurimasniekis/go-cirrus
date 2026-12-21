# Installation

Cirrus is one static binary with the web interface embedded, and one
SQLite database. It runs in a container or directly on a host.

## Docker

The image is built from the `Dockerfile` at the repository root:

```sh
make image                      # docker build -t cirrus:dev .
docker volume create cirrus-data
docker run -d --name cirrus \
  -p 8090:8090 \
  -v cirrus-data:/data \
  -e CIRRUS_HTTP_EXTERNAL_URL=http://localhost:8090 \
  -e CIRRUS_BOOTSTRAP_PASSWORD='choose-a-long-password' \
  cirrus:dev
```

What the image contains and sets:

| | |
|---|---|
| Base | `gcr.io/distroless/static-debian12:nonroot`: no shell, no package manager |
| User | `nonroot` (UID 65532). The data directory must be writable by it. |
| Binary | `/usr/local/bin/cirrus`, entry point; the default command is `serve` |
| Environment | `CIRRUS_HTTP_LISTEN=0.0.0.0:8090`, `CIRRUS_DATA_DIR=/data` |
| Volume | `/data`: the database, `master.key` and `snapshots/` |
| Port | 8090 |
| Health check | `cirrus healthcheck`, which requests `/readyz` on the listen port |

With a bind mount instead of a volume, give the directory to UID 65532
first: `sudo chown 65532:65532 ./data`.

Release tags (`v*`) build a multi-arch image and push it with version tags to
`ghcr.io/aurimasniekis/cirrus` and `docker.io/aurimasniekis/cirrus`. Until a release
exists, build the image yourself.

## Docker Compose

[`deploy/docker-compose.yml`](../deploy/docker-compose.yml) runs one
Cirrus service built from the repository, with a named volume, port 8090
and the image's health check. Settings come from `deploy/cirrus.env`:

```sh
cp deploy/cirrus.env.example deploy/cirrus.env
$EDITOR deploy/cirrus.env       # external URL and first password
docker compose -f deploy/docker-compose.yml up -d --build
docker compose -f deploy/docker-compose.yml logs -f cirrus
```

[Pulse](pulse.md) is not part of the file: it is its own deployment, and
Cirrus publishes to it only with credentials Pulse issued. The file's
comments show how to join Pulse's Compose network.

## From source

Requirements:

- Go (the version in `go.mod`);
- Node and pnpm, for the web interface.

```sh
make web      # builds web/ into internal/webui/dist
make build    # bin/cirrus, with the web interface embedded
./bin/cirrus serve
```

`make build` embeds whatever is in `internal/webui/dist`. Without
`make web` first, the server runs, but the web interface answers `503`
with "The web interface is not part of this build". The API, MCP and
TerraLink work either way.

Releases built by GoReleaser also contain the web interface: the release
runs `make web` before it builds.

### Commands

| Command | Does |
|---|---|
| `cirrus serve` | Runs the server. |
| `cirrus create-admin [-username admin]` | Creates an administrator; the password is one line on standard input. |
| `cirrus config [-env]` | Prints an example configuration file, or the environment variables. |
| `cirrus openapi` | Prints the OpenAPI document of the management API. |
| `cirrus version [-json]` | Prints the version. |
| `cirrus healthcheck [-url URL] [-timeout D]` | Requests the readiness endpoint and exits non-zero when it is not healthy. |

`serve` and `create-admin` take `-config <file>` and one flag per
configuration key, such as `-http.listen` or `-data.dir`. See
[configuration](configuration.md).

## First start

On the first start Cirrus:

1. creates the data directory and the database, and applies the
   migrations;
2. creates `master.key` in the data directory, unless
   `secrets.master_key` is set, and logs
   `created a master key; back it up, stored secrets cannot be read without it`;
3. adds provider instances that need neither a key nor accepted terms:
   Open-Meteo (`open-meteo`), Meteo.lt (`meteo-lt`) and MeteoAlarm
   (`meteoalarm`). MET Norway is left out until a person accepts its
   terms;
4. creates the first administrator, if no user exists and
   `bootstrap.password` is set.

### The first administrator

Either:

- **Set `CIRRUS_BOOTSTRAP_PASSWORD`** (and optionally
  `CIRRUS_BOOTSTRAP_USERNAME`, default `admin`) for the first start. Cirrus
  creates the account and logs `created the first administrator`. The
  values are ignored once a user exists; remove them afterwards.
- **Or run `create-admin`** with the server stopped. The database is
  locked while a server has it open, so a second process cannot use it.

  ```sh
  printf '%s\n' 'choose-a-long-password' | cirrus create-admin -username admin
  ```

  In Docker Compose:

  ```sh
  docker compose -f deploy/docker-compose.yml stop cirrus
  printf '%s\n' 'choose-a-long-password' | \
    docker compose -f deploy/docker-compose.yml run --rm -T cirrus create-admin -username admin
  docker compose -f deploy/docker-compose.yml start cirrus
  ```

Without either, Cirrus logs
`no user exists; set bootstrap.password or run: cirrus create-admin` and
nobody can sign in.

Administrators then add other people under the users page (permission
`users:manage`) with one of four roles:

| Role | May |
|---|---|
| `viewer` | See locations, weather, history, warnings and rules. |
| `operator` | Also manage locations and rules. |
| `manager` | Also manage providers, MCP clients, Pulse and webhooks; read settings and the audit log. |
| `admin` | Everything, including users, settings and TerraLink. |

### The master key

Back up `master.key` (or the key you configured) together with the
database, and keep the copy apart from database backups. Without it,
Cirrus does not open the database. See
[backup and restore](backup-restore.md).

## Behind a reverse proxy

Terminate TLS at the proxy and forward to port 8090. Then:

- Set `CIRRUS_HTTP_EXTERNAL_URL` to the public origin, such as
  `https://cirrus.example.com`, with no path. The sign-in API refuses any
  unsafe request whose `Origin` is not this URL, so a wrong value shows as
  `403 csrf_failed` on sign-in. With an `https://` URL the session cookie is
  marked `Secure`.
- Set `CIRRUS_HTTP_TRUSTED_PROXIES` to the proxy's address, so the client
  address in logs, rate limits and the audit log comes from
  `X-Forwarded-For`.
- Serve Cirrus at the root of its host name. Paths are not rewritten.
- A proxy that compresses responses can change the strong `ETag` of an answer:
  nginx `gzip` (it compresses JSON only when `gzip_types` includes
  `application/json`) makes it weak, `W/"…"`; Caddy `encode` appends the
  coding inside the quotes, `"…-gzip"` (or `-zstd`, `-br`); Traefik
  `compress` leaves it alone. Cirrus accepts all of these in `If-Match`
  (a suffix only when what remains is a tag it issued) and the web interface
  cleans them too, so saving works either way. Other API clients can send the
  tag as they received it.
- Do not buffer responses of `/api/v1/changes`: it is a Server-Sent Events
  stream. The MCP endpoint `/mcp` also streams.

Example for Caddy:

```
cirrus.example.com {
    reverse_proxy 127.0.0.1:8090
}
```

Example for nginx:

```nginx
server {
    listen 443 ssl;
    server_name cirrus.example.com;
    # ssl_certificate and ssl_certificate_key here

    location / {
        proxy_pass http://127.0.0.1:8090;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_http_version 1.1;
        proxy_buffering off;
        proxy_read_timeout 1h;
    }
}
```

Cirrus can also serve HTTPS itself with `http.tls_cert` and
`http.tls_key`.

## First steps

Sign in at the external URL with the first administrator.

1. **Set the operator contact.** Under Settings → General, set `contact`
   to an email address or URL where providers can reach you. Cirrus sends
   it in the User-Agent of every provider request. MET Norway requires
   it. Set it before adding MET Norway, so its first requests carry it.
2. **Accept MET Norway's terms, if you want its forecasts.** Read the
   terms (see [data licensing](data-licensing.md#met-norway)), then add a
   provider of type `met_norway` with the terms accepted. Cirrus records
   who accepted and when; the instance stays unusable until then. Through
   the API:

   ```sh
   curl -X POST https://cirrus.example.com/api/v1/providers \
     -H "Authorization: Bearer $CIRRUS_TOKEN" -H 'Content-Type: application/json' \
     -d '{"type": "met_norway", "config": {}, "accept_terms": true}'
   ```

3. **Add a location.** Search for a place, or give coordinates. Cirrus
   binds it to the nearest stations, forecast places and warning areas,
   starts collecting, and backfills the past
   `initial_backfill_days` (7 by default) where a provider has history.

   ```sh
   curl -X POST https://cirrus.example.com/api/v1/locations \
     -H "Authorization: Bearer $CIRRUS_TOKEN" -H 'Content-Type: application/json' \
     -d '{"name": "Vilnius", "slug": "vilnius", "latitude": 54.6872, "longitude": 25.2797,
          "timezone": "Europe/Vilnius", "privacy": "approximate"}'
   ```

Then, as needed:

- check the units, time zone and retention under Settings;
- create [rules](weather-model.md#rules);
- create [MCP clients](mcp.md) for agents;
- connect [Pulse](pulse.md) or add [webhooks](integrations.md#webhooks);
- manage the same configuration with [Terraform](terralink.md).

The `curl` examples use an API token; how to create one is in
[integrations](integrations.md#api-tokens).
