# A tour of the web interface

The web interface is built into the binary: sign in and these screens are there. Every screenshot on this page is a
capture of the real interface on invented data (capital cities, made-up weather); no provider was asked for anything.
`make shots` regenerates them ([Building and testing](/development/testing)).

## Home

Home shows one location, or several side by side on one chart. Warnings in force come first, then the current
conditions and the next 48 hours.

<Shot name="home" alt="Cirrus home for Vilnius: a wind warning in force, current conditions and the start of the 48-hour strip" caption="Home, one location." />

<Shot name="home-side-by-side" alt="Cirrus home with four capital cities side by side: a warning in force and a 48-hour temperature chart for each place" caption="Home, four locations side by side. Each line is that location's own forecast; nothing is averaged." />

## A location

The overview of a location shows its current conditions, where each value came from, and how fresh it is. A value is
labelled measured or modeled, and the sources line says which metrics each provider supplied.

<Shot name="location" alt="Cirrus overview of Vilnius with a warning, current conditions and the providers that supplied them" caption="Overview: current conditions and their provenance." />

The forecast tab charts the hours and days ahead from the location's preferred provider, and can compare providers or
show how a forecast changed between runs.

<Shot name="forecast" alt="Cirrus 48-hour forecast for Vilnius with temperature, rain probability and precipitation charts" caption="Forecast." />

The sources tab shows which providers collect for the location, how each is doing, and what each offers there.

<Shot name="sources" alt="Cirrus sources tab for Vilnius listing the providers, their health and what each offers for the location" caption="Sources: providers, their health and their capabilities for the place." />

## Nearby roads and rivers

Road weather stations and river gauges near a location show what the road or the river is doing, kept apart from the
location's own weather ([providers](/guide/providers)).

<Shot name="nearby" alt="Cirrus nearby roads and rivers card for Vilnius with road surface temperatures and river water levels" caption="Nearby roads and rivers." />

## History and accuracy

History charts what was measured and modeled, compares periods, and scores each provider's past forecasts against what
was measured, by how far ahead they were made.

<Shot name="history" alt="Cirrus history for Vilnius with a summary of seven days and charts of temperature, precipitation, wind and humidity" caption="History: summary and charts." />

<Shot name="accuracy" alt="Cirrus forecast accuracy table for Vilnius comparing three providers by lead time" caption="Forecast accuracy per provider and lead time." />

## Warnings and rules

Official warnings from MeteoAlarm are shown as issued, with their issuer and validity. Your own rules are kept apart
from them: a rule is never a warning ([weather model](/guide/weather-model)).

<Shot name="alerts" alt="Cirrus active alerts page showing one moderate wind warning for Vilnius County" caption="Active alerts." />

<Shot name="rules" alt="Cirrus weather rules list with four rules and the state of each at its locations" caption="Rules and their state at each location." />

## MCP clients

Each assistant gets its own client with its own locations, coordinate precision, history limit and rate limit
([MCP](/guide/mcp)). The request log shows which tools it called.

<Shot name="mcp-clients" alt="Cirrus MCP clients list with three clients, their locations, limits and state" caption="MCP clients." />

<Shot name="mcp-requests" alt="Cirrus MCP request log listing the time, client, tool, outcome and duration of recent tool calls" caption="MCP request log." />

## Providers

Settings lists the provider instances in use and what each kind of provider offers, with its licence and terms
([data licensing](/guide/data-licensing)).

<Shot name="providers" alt="Cirrus weather providers settings listing five providers, all healthy, and what each offers" caption="Weather providers." />

## On a phone

The interface follows the screen: below 768 px wide a tab bar replaces the sidebar.

<div class="cirrus-shots-pair">

<Shot name="phone-home" alt="Cirrus home on a phone showing the Vilnius wind warning and the current temperature" caption="Home on a phone." />

<Shot name="phone-location" alt="Cirrus location page for Oslo on a phone with current conditions and the tab bar below" caption="A location on a phone." />

</div>
