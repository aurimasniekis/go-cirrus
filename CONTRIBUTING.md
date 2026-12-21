# Contributing to Cirrus

Thanks for helping. This file lists the conventions. How to install and
run Cirrus is in [docs/installation.md](docs/installation.md); how it is
built is in [docs/architecture.md](docs/architecture.md).

## Before you start

- For anything larger than a small fix, open an issue first so the approach
  can be agreed on.
- Security problems are not reported in issues; see [SECURITY.md](SECURITY.md).
- A new weather provider follows
  [Adding a provider](docs/providers.md#adding-a-provider). Read its terms
  first: Cirrus only uses sources whose terms allow what it does with them
  (see [data licensing](docs/data-licensing.md)).

## Commits

Commit messages follow [Conventional Commits 1.0.0](https://www.conventionalcommits.org/en/v1.0.0/):

```
<type>(<optional scope>): <description>

<optional body>
```

Types used in this repository include `feat`, `fix`, `docs`, `test`,
`build`, `ci`, `refactor`, `perf` and `chore`. The scope is usually the
package. Examples from the history:

```
feat(rules): evaluate weather rules with hysteresis, duration and cooldown
fix(catalog): bind locations to providers added after them
build: drop the CalDAV test server from CI and the Makefile
```

Mark breaking changes with `!` after the type or a `BREAKING CHANGE:` footer.

## Go code

- Format with `gofmt`. `make lint` fails when a file under `cmd`,
  `internal` or `migrations` is not formatted.
- `make lint` also runs `go vet` and golangci-lint (the version pinned in the
  Makefile, configuration in `.golangci.yml`).
- `make check` runs `lint` and the race-enabled test suite; run it before
  sending a change.
- Database changes are new files in `migrations/` (`NNNN_name.sql`); never
  edit a migration that has been released.
- Handlers return `apperr` errors (go-x `apperr`); any other error becomes
  an `internal_error` 500 whose details stay in the server log.
- Every management API operation names exactly one permission
  (`internal/identity/permissions.go`).
- MCP tools are read-only and see only what a client's grants allow
  (`internal/clients`); never give a tool a path around them.

## Tests

- Add or update tests with every behaviour change.
- Unit tests run with `make test` / `make race`.
- Provider adapters are tested against recorded responses, and every
  adapter must pass the contract test (`internal/provider/providertest`).
  Changes to an adapter should also pass `make live`, which runs the
  adapters' live tests against the real provider APIs (network).
- `make dev` runs the server behind Vite's dev server for web work.
- `make shots` regenerates the screenshots of the README and the site on invented data (see
  `web/e2e/shots/`); review every image by eye before committing it.
- Web changes: `make web-check` (type check, lint, unit tests); `make e2e`
  for the Playwright tests.

## Generated files

- `api/openapi.yaml` is generated from the registered operations. After
  changing the management API run `make gen`, which also regenerates the
  TypeScript types of the web interface. CI fails when `api/openapi.yaml` or
  the web types are out of date.

## Documentation

Update `docs/` when behaviour, configuration or the API changes. Describe
only what the code does; mark planned work as not yet implemented. Links
between documents are relative and may point to a heading, so check them
when you rename one.

## License

By contributing you agree that your contributions are licensed under the
Apache License 2.0.
