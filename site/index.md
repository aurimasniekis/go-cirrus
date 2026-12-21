---
layout: home

hero:
  name: Cirrus
  text: Your weather, from several sources, with provenance.
  tagline: A self-hosted weather service. Forecasts, observations, history, official warnings and nearby road and river sensors for your places, in one Go binary on SQLite with the web interface built in, and an MCP server for AI agents.
  image:
    src: /logo.svg
    alt: Cirrus logo, a cloud
  actions:
    - theme: brand
      text: What is Cirrus?
      link: /guide/what-is-cirrus
    - theme: alt
      text: Install it
      link: /operators/install
    - theme: alt
      text: Data licensing
      link: /guide/data-licensing

features:
  - title: Several providers, side by side
    details: Open-Meteo, Meteo.lt, MET Norway and MeteoAlarm, plus Via Lietuva for nearby road sensors and Meteo.lt for river and lake gauges. Every value records its provider, how it was produced and when it was fetched. Forecasts are compared, never averaged.
    link: /guide/providers
  - title: Per-location source order
    details: Each location lists its providers in order. Current conditions fall back metric by metric; a forecast fills metrics its source lacks from the next ones.
    link: /guide/weather-model
  - title: History and accuracy
    details: Observations, daily summaries and every forecast as it was made, with forecast accuracy per provider and lead time.
    link: /guide/concepts
  - title: Official warnings and rules
    details: MeteoAlarm warnings kept as issued through their CAP lifecycle, and your own rules with duration, cooldown and hysteresis.
    link: /guide/weather-model
  - title: Assistants and automations
    details: Read-only MCP tools with per-client grants, events to Pulse and signed webhooks, and a REST API with an OpenAPI document.
    link: /guide/mcp
  - title: Terraform
    details: Manage locations, providers, rules, MCP clients, webhooks and settings through TerraLink.
    link: /guide/terralink
  - title: Honest about data licences
    details: Each provider's licence and terms, what Cirrus does about them and what stays your responsibility.
    link: /guide/data-licensing
  - title: Yours to run
    details: One static binary, SQLite and a data directory. Docker, Compose or from source, with online backup and restore.
    link: /operators/install
---

<div class="cirrus-home-shots">

<Shot name="home-side-by-side" alt="Cirrus home with four capital cities side by side: a warning in force and a 48-hour temperature chart for each place" caption="Home: several places side by side, with the warnings in force." />

<Shot name="location" alt="Cirrus location page for Vilnius with a wind warning, current conditions and the provider each value came from" caption="A location: current conditions, each value with the provider that measured or modeled it." />

[A tour of the web interface](/guide/tour) shows the rest: forecasts, history, accuracy, warnings, nearby roads and rivers, rules, MCP clients and providers.

</div>
