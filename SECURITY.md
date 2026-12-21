# Security policy

## Reporting a vulnerability

Please do not open a public issue for security problems.

Report vulnerabilities privately through GitHub: on the repository page open
**Security → Advisories → Report a vulnerability** (a private security
advisory). Include:

- the affected version or commit,
- a description of the problem and its impact,
- steps to reproduce or a proof of concept,
- any suggested fix.

You will get an acknowledgement, and the advisory is used to agree on a fix
and a disclosure date. Please give a reasonable time to release a fix before
disclosing publicly.

## Supported versions

Cirrus has not had a tagged release yet. Security fixes are made on the
`main` branch only; run a build of the latest `main`. Once releases exist,
only the latest release will receive security fixes.

## Scope

Of particular interest:

- an MCP client reading locations, coordinates, history or tools beyond
  its grants and disclosure level,
- an MCP token being accepted by the management API, or an API token
  doing more than its permissions and its owner's role allow,
- server-side request forgery through provider endpoints or webhook URLs,
- exposure of provider API keys, webhook secrets, Pulse credentials,
  tokens or the master key,
- authentication, session or CSRF weaknesses in the management API and the
  web interface,
- tampering with the audit log going undetected,
- text from a provider (such as warning descriptions) reaching an agent in
  a way that lets it pass as instructions rather than data.

Problems in the weather providers' own services belong with those
providers.

How Cirrus defends against these is described in
[Security boundaries](docs/architecture.md#security-boundaries).
