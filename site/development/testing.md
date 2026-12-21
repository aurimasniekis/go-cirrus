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
| `make live` | The provider adapters' live tests against the real provider APIs (network; sets `CIRRUS_LIVE`). |
| `make site` | Builds this site. The build fails on a dead link ([Publishing the site](/development/publishing)). |

Provider adapters are tested against recorded responses, and every adapter must pass the contract test in
`internal/provider/providertest`. Live tests run only when `CIRRUS_LIVE` is set; run them sparingly, since they use the
providers' public services under their terms ([Data licensing](/guide/data-licensing)).

## Generated files

`api/openapi.yaml` is generated from the registered operations by `make gen`, which also regenerates the web
interface's TypeScript types. CI fails when either is out of date. This site's [HTTP API](/reference/api) page is generated
from `api/openapi.yaml` at build time and is not committed.
