# Concepts

A short map of the ideas Cirrus is built on. Each section points to the page that defines it precisely.

## Locations

A location is a place Cirrus collects weather for. Its **sources** say which provider instances it draws on and in
which order ([locations and source selection](/guide/weather-model#locations-and-source-selection)). Locations can be
private: coordinates in events and for MCP clients follow the location's and the client's privacy settings.

## Providers and source order

A provider is an **adapter** (code for one service, such as Open-Meteo) plus one or more configured **instances**. A
location's source order decides which instance is preferred for each capability and which are fallbacks. What each
provider supplies is in the [capability matrix](/guide/providers#capability-matrix).

## Provenance

Every value records its provider, whether it was measured or modeled, when it was observed or issued and when it was
fetched, so an answer can always say where a number came from ([principles](/guide/weather-model#principles),
[freshness](/guide/weather-model#freshness)). A missing value is unknown, never zero.

## History and accuracy

Cirrus keeps observations, daily summaries and each forecast as it was made, and scores forecasts against measurements
per provider and lead time ([comparison and history](/guide/weather-model#comparison-and-history),
[accuracy](/guide/weather-model#accuracy)). Retention is a setting
([retention](/operators/configuration#retention)).

## Warnings

Official warnings come from MeteoAlarm, are matched to locations, and are followed through their CAP lifecycle. Their
text is kept as issued and shown with the provider's notice ([warnings](/guide/weather-model#warnings),
[data licensing](/guide/data-licensing#meteoalarm-eumetnet)).

## Rules

A rule is a condition on current, forecast, daily or warning data, with a minimum duration, a cooldown and hysteresis.
Rules publish events when they start and stop holding ([rules](/guide/weather-model#rules)).

## Nearby road and river sensors

Road weather stations near a location (from Via Lietuva) and river and lake gauges (from Meteo.lt) are shown and served as extra local readings. They are kept apart
from the location's weather: they never fill current conditions, history or forecast comparisons
([nearby readings](/guide/providers#nearby-readings)).

## MCP

AI agents read Cirrus through MCP clients, each with its own token, location grants, coordinate precision and limits
([MCP](/guide/mcp)).

## Pulse, webhooks and TerraLink

Events go to [Pulse](/guide/pulse) and to signed [webhooks](/reference/integrations#webhooks) from a transactional
outbox. Locations, providers, rules, MCP clients, webhooks and settings can be managed as Terraform resources through
[TerraLink](/guide/terralink).
