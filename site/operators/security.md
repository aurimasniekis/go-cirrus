<!--@include: ../../SECURITY.md-->

## Security boundaries in the application

How Cirrus protects what it holds is described in the architecture
document; the parts an operator relies on:

- [People and API tokens](/development/architecture#people-and-api-tokens) and
  [MCP clients](/development/architecture#mcp-clients): who can read what.
- [The SSRF guard](/development/architecture#ssrf-guard): what outgoing requests (providers, webhooks) may reach.
- [Secrets at rest](/development/architecture#secrets-at-rest): provider keys, webhook secrets and Pulse credentials
  are sealed with the [master key](/operators/configuration#master-key).
- [The audit log](/development/architecture#audit-log), which is tamper-evident and can be verified
  ([restore check](/operators/backup#restoring)).

Run Cirrus behind a TLS-terminating [reverse proxy](/operators/install#behind-a-reverse-proxy), set the
[external URL](/operators/configuration#external-url) to the address people use, and keep the master key apart from
database backups ([backup and restore](/operators/backup)).
