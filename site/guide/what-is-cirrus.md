# What is Cirrus?

Cirrus is a self-hosted weather service. It collects current conditions, forecasts, history, air quality and official
warnings for your places from several weather providers, keeps them in one SQLite database, and serves them to people,
automations and AI agents.

It is one Go binary with the web interface embedded. It is managed through the web interface, a REST API and Terraform
(through [TerraLink](/guide/terralink)), and agents read it through [MCP](/guide/mcp).

## What it does

- **Several providers, side by side.** Open-Meteo, Meteo.lt, MET Norway and MeteoAlarm, plus Via Lietuva for nearby road
  sensors and Meteo.lt for river and lake gauges. Every value records which provider supplied it, how it was produced and when it was fetched. Forecasts from
  different providers are compared, never averaged into one. See [Providers](/guide/providers).
- **Per-location source order.** Each location lists its providers in order. Current conditions fall back metric by
  metric; a forecast comes from the first provider that answers, and metrics it lacks are filled from the next ones.
- **History and accuracy.** Observations, daily summaries and every forecast as it was made, with backfills and
  retention. Forecast accuracy per provider and lead time, and forecast changes between runs.
- **Official warnings.** MeteoAlarm warnings, matched to locations and followed through their CAP lifecycle, with the
  text kept as issued.
- **Rules.** Conditions on current, forecast, daily and warning data, with minimum duration, cooldown and hysteresis.
- **Events.** Weather, warning, rule and provider events, published to [Pulse](/guide/pulse) and to signed webhooks
  from a transactional outbox ([event model](/reference/events)).
- **MCP.** Read-only tools for AI agents. Each client has its own token, location grants, coordinate precision, history
  limit and rate limit ([MCP](/guide/mcp)).
- **Operations.** Users with roles and optional OIDC single sign-on, scoped API tokens, a tamper-evident audit log,
  Prometheus metrics, health endpoints, a change feed and CSV and JSON export
  ([Integrations](/reference/integrations)).

<Shot name="home-side-by-side" alt="Cirrus home with four capital cities side by side: a warning in force and a 48-hour temperature chart for each place" caption="The web interface: several places side by side. The data in every screenshot on this site is invented." />

See [a tour of the web interface](/guide/tour) for the other screens.

## Weather data has its own licences

The Apache 2.0 licence covers Cirrus's code, not the weather data it collects. Each provider's data comes with its own
licence and terms, and running Cirrus makes you responsible for following them. Read
[Data licensing](/guide/data-licensing) before you enable a provider or publish its data.

## Where next

- To run it: [Installation](/operators/install), then [Configuration](/operators/configuration).
- To understand it: [Concepts](/guide/concepts) and the [weather model](/guide/weather-model).
- To integrate with it: the [HTTP API](/reference/api), [MCP](/guide/mcp), [events](/reference/events).
