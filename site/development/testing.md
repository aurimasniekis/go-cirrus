# Building and testing

The conventions for changes (commits, Go code, tests, documentation) are in [Contributing](/development/contributing).
This page lists the commands.

## Requirements

- Go (the version in `go.mod`)
- Node and pnpm, for the web interface and this site
- Docker, only for `make image`

## Build

| Command | What it does |
|---|---|
| `make web` | Builds the web interface (into the directory the binary embeds). |
| `make build` | Builds a static `bin/cirrus` (CGO disabled). |
| `make image` | Builds the container image (`docker build -t cirrus:dev .`). |
| `make dev` | Runs the server behind Vite's dev server for web work. |

## Checks

| Command | What it runs |
|---|---|
| `make test` | `go test ./...` |
| `make race` | The Go tests with the race detector, uncached. |
| `make lint` | `go vet`, golangci-lint and the gofmt check. |
| `make check` | `make lint` and `make race`. |
| `make web-check` | The web interface's type check, lint and unit tests. |
| `make e2e` | The Playwright end-to-end tests. |
| `make site-check` | Checks that every screenshot the pages and the README show exists and has alt text, and that none is unused. |
| `make live` | The provider adapters' live tests against the real provider APIs (network; sets `CIRRUS_LIVE`). |
| `make site` | Builds this site. The build fails on a dead link ([Publishing the site](/development/publishing)). |

## Screenshots

The screenshots in the README and on this site (`site/public/screenshots`) are captures of the real web interface on
invented data. `make shots` regenerates them: it builds the interface and the binary, starts a server on a fresh
data directory, writes capital cities and made-up weather into its database
(`web/e2e/shots/seed.ts`), and takes the pictures with Playwright (`web/e2e/shots/shots.spec.ts`). Install
Chromium once with `cd web && pnpm exec playwright install chromium`. The providers are switched off in the database
while the server starts, so nothing is ever fetched from one, and there is no `CIRRUS_LIVE`.

Look at every image before committing: nothing real may be visible (no own places, addresses, names or tokens). If a
browser cannot start in its sandbox (typically a container without the privileges Chromium's sandbox needs),
`SHOTS_BROWSER_ARGS` passes it extra flags, usually `SHOTS_BROWSER_ARGS="--no-sandbox --no-zygote --single-process" make shots`.
Leave it unset anywhere else.

Provider adapters are tested against recorded responses, and every adapter must pass the contract test in
`internal/provider/providertest`. Live tests run only when `CIRRUS_LIVE` is set; run them sparingly, since they use the
providers' public services under their terms ([Data licensing](/guide/data-licensing)).

## Generated files

`api/openapi.yaml` is generated from the registered operations by `make gen`, which also regenerates the web
interface's TypeScript types. CI fails when either is out of date. This site's [HTTP API](/reference/api) page is generated
from `api/openapi.yaml` at build time and is not committed.
