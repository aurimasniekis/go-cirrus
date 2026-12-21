# Publishing the site

The site is built from `site/` (VitePress) and deployed to GitHub Pages at
`https://aurimasniekis.github.io/go-cirrus/` by the `pages` workflow (`.github/workflows/pages.yaml`). It requires
**Settings → Pages → Source: GitHub Actions** in the repository.

## Reading it locally

```sh
make site                    # installs the dependencies and builds site/.vitepress/dist (needs Node and pnpm)
cd site && pnpm preview      # serves the built site
make site-dev                # or: a live-reloading development server
```

`make site` runs `pnpm build`, which does two things in order:

1. `scripts/gen-api.mjs` writes the [HTTP API](/reference/api) page from `api/openapi.yaml`.
2. `vitepress build` renders the pages and fails on a dead link.

## Where the pages come from

Most pages are not written in `site/`. A guide, an operator or a reference page lives once, in `docs/` (or, for the
security policy and the contribution guide, in `SECURITY.md` and `CONTRIBUTING.md`), where it is also readable in the
repository. The site page is one line: a VitePress include directive, an HTML comment holding `@include:` and the
relative path of the source file. Relative links in those files (`weather-model.md#rules`) are mapped to site pages
in `.vitepress/config.mts`; a link to a file outside the documents goes to the repository on GitHub.

| Site section | Source |
|---|---|
| Guide | `docs/weather-model.md`, `providers.md`, `data-licensing.md`, `mcp.md`, `pulse.md`, `terralink.md`. "What is Cirrus?" and "Concepts" are written in `site/guide/`. |
| Operators | `docs/installation.md`, `configuration.md`, `backup-restore.md` and `SECURITY.md`. "Upgrading" is written in `site/operators/`. |
| Reference | `docs/event-model.md`, `docs/integrations.md` and, generated at build time, `api/openapi.yaml`. |
| Development | `docs/architecture.md`, `CONTRIBUTING.md`. "Building and testing", this page and the release notes are written in `site/development/`. |

## The workflow

A pull request or push that touches `site/`, `docs/`, `README.md`, `CONTRIBUTING.md`, `SECURITY.md`,
`api/openapi.yaml` or the workflow builds the site. Only a push to `main` (or a manual run) deploys it. Actions are
pinned by commit SHA.
