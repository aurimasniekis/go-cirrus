# Data licensing and provider terms

Cirrus stores weather data from other organisations and shows it through
the web interface and API, MCP tools, Pulse events and webhooks. Each
provider's data carries a licence and terms of use. This page sets out
what they require and what Cirrus does about each requirement. It also
lists what remains your responsibility as the operator.

This is a summary written for operators, not legal advice. The provider's
own terms (linked below) are what bind you, and providers change them, so
read them before you enable a provider. Re-read them if you use Cirrus
commercially or publish its data.

## What Cirrus does for every provider

- **Attribution follows the data.** Every provider has an attribution
  line (Settings → Providers shows it). Cirrus returns it with every
  answer that uses the provider's data:
  - current conditions, forecasts, history and comparisons in the API and
    web interface;
  - every MCP tool result (`attribution`);
  - forecast and condition events on Pulse and webhooks (`attribution` in
    the payload);
  - CSV exports, as `#` comment lines after the data;
  - JSON exports, as an `attribution` field.
- **Provenance per value.** Each value says which provider supplied it,
  whether it was measured, modeled, forecast or derived, and when it was
  retrieved. Cirrus never averages forecasts from different providers into
  one value that no provider actually produced.
- **Quotas are respected, not circumvented.**
  - Each provider instance has request limits at or below the provider's
    published ones, and responses are cached for at least the provider's
    minimum time (or its `Expires` header).
  - A 429 or 5xx answer backs off exponentially and honours `Retry-After`.
  - Cirrus never rotates credentials or addresses to get around a quota.
- **Identification.** Requests carry the User-Agent
  `cirrus/<version> (+https://github.com/aurimasniekis/go-cirrus; <contact>)`,
  where the contact is the one you set under **Settings → General →
  Contact**. Set it to an address you read: MET Norway requires it, and
  other providers use it to reach you before they block you.
- **Credentials stay private.** API keys are encrypted at rest with the
  master key. They never appear in API responses, logs, events, MCP
  results or error messages: the UI shows only a hint (the last
  characters).
- **Official warnings are never invented or rewritten.**
  - Warnings come only from official sources (MeteoAlarm/CAP). Cirrus
    never derives a "warning" from forecast thresholds: that is what
    [weather rules](weather-model.md#rules) are for, and rules are always
    labelled as the owner's own thresholds.
  - Warning text, instructions and the issuer are kept and shown as
    received. No language model rewrites or summarises them.

## Open-Meteo

| | |
|---|---|
| Licence | [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) |
| Terms | <https://open-meteo.com/en/terms> |
| Attribution | "Weather data by Open-Meteo.com (CC BY 4.0)" |
| Key | Optional (needed for commercial use) |

- **Commercial use needs a key or your own instance.** The free API is
  for non-commercial use only, under 10,000 calls a day, 5,000 an hour
  and 600 a minute. If you use Cirrus commercially, either enter an API
  key (Cirrus then uses `customer-api.open-meteo.com`) or point the
  provider at a self-hosted Open-Meteo instance. A self-hosted instance
  usually sits on a private network: allow its range under **Settings →
  Network**.
- **Storing and sharing:** both are allowed under CC BY 4.0 with
  attribution, which Cirrus attaches.
- **Data quality:** Open-Meteo's "current" values are 15-minute model
  estimates, not measurements. Cirrus labels them `modeled_current`.
  History comes from reanalysis (ERA5 and similar) and is labelled
  `reanalysis`, never `observed`.

## Meteo.lt (LHMT)

| | |
|---|---|
| Licence | [CC BY-SA 4.0](https://creativecommons.org/licenses/by-sa/4.0/) |
| Terms | <https://api.meteo.lt/> |
| Attribution | "Data source: Lithuanian Hydrometeorological Service under the Ministry of Environment (LHMT), meteo.lt, CC BY-SA 4.0" |
| Key | None |

- **Rate limits.** At most 180 requests a minute and 20,000 a day per IP
  address. Exceeding them can get the address blocked. Cirrus's limiter
  stays well below this. Responses carry no cache headers, so Cirrus
  polls on its own schedule: observations every 20 minutes, forecasts
  hourly.
- **ShareAlike: read this if you share data onward.**
  - CC BY-SA requires anything you build from LHMT data and share (an
    adapted database, derived statistics, a published chart) to be shared
    under CC BY-SA 4.0 or a compatible licence.
  - Showing the data to yourself, or in a private installation, shares
    nothing.
  - Once you publish (a public dashboard, webhooks to third parties, a
    dataset exported from Cirrus), the LHMT-derived part must carry CC
    BY-SA 4.0 and the attribution.
  - Cirrus keeps LHMT values marked with their provider, so you can tell
    which part of an export is ShareAlike. Mixing them with CC BY data
    from other providers in one published table makes the table
    ShareAlike.
- **Stations.** Cirrus picks the nearest station automatically (within
  **Settings → Collection → Farthest station**). You can pin another
  under the location's sources. The station's name and distance are shown
  with every observation.

- **River gauges.** The hydrological stations (water level and
  temperature) come from the same API under the same licence and
  attribution, and count towards the same rate limits: one request per
  gauge near a location, hourly.

## Via Lietuva (road weather)

| | |
|---|---|
| Licence | [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/) |
| Terms | <https://maps.eismoinfo.lt/portal/apps/sites/#/npp/pages/rights> (the national access point's rights page) |
| Data | <https://eismoinfo.lt/open-data> |
| Attribution | "Road weather: © AB Via Lietuva, eismoinfo.lt, CC BY 4.0" |
| Key | None |

- **What it is.** The road weather stations of Lithuania's state road
  administration, published as open data. Cirrus reads one public feed
  (`/weather-conditions-service`) every 10 minutes and nothing else.
- **No published rate limit.** Cirrus asks at most once every few
  minutes, and its limiter allows one request every 5 seconds.
- **Credit Via Lietuva** wherever its readings appear. Cirrus does this
  with the attribution line under the nearby card and in MCP answers.

## MET Norway

| | |
|---|---|
| Licence | [NLOD 2.0 and CC BY 4.0](https://api.met.no/doc/License) |
| Terms | <https://api.met.no/doc/TermsOfService> |
| Attribution | "Data from MET Norway (NLOD 2.0, CC BY 4.0)" |
| Key | None, but the terms must be accepted |

- **A person must accept the terms.**
  - Cirrus does **not** add MET Norway to a new installation. To use it,
    add the provider under Settings → Providers, read the terms, and tick
    *I accept the terms*. Cirrus records who accepted them and when, in
    the provider and in the audit log.
  - The same applies through Terraform (`accept_terms = true`): applying
    it counts as acceptance by the API token's owner.
- **Identification is mandatory.** MET Norway blocks requests without a
  User-Agent that names the application and a contact. Set **Settings →
  General → Contact** before you enable it.
- **Request pattern.**
  - Fewer than 20 requests a second.
  - The same request no more often than every 30 minutes in the Nordic
    area and every 3 hours elsewhere, and never before the `Expires`
    header.
  - Cirrus caches by `Expires`, sends `If-Modified-Since`, and fetches
    forecasts hourly at most.
  - Coordinates are rounded to four decimals as MET Norway asks, so
    nearby locations share cached answers.
- **Credit "MET Norway"** wherever its data is shown. Cirrus does this
  with the attribution line.

## MeteoAlarm (EUMETNET)

| | |
|---|---|
| Licence | Re-use permitted under MeteoAlarm's terms (CC BY 4.0-like, with redistribution conditions) |
| Terms | <https://meteoalarm.org/en/live/page/terms-and-conditions> |
| Attribution | "Warnings: EUMETNET – MeteoAlarm (meteoalarm.org) and the issuing national weather service" |
| Key | None |

MeteoAlarm's redistribution terms carry specific obligations.

| Obligation | What Cirrus does |
|---|---|
| Name the issuing national weather service | Every warning keeps its `sender`/issuer name, shown in the UI and included in API, MCP and event payloads. |
| Show the time of issue | `sent_at` is kept and shown with each warning. |
| Link to meteoalarm.org | The attribution and each warning's `web` link point there. |
| Keep the original text beside any change | Cirrus never changes warning text. Headline, description and instruction are stored and returned as received, in each language the feed provides. |
| Publish MeteoAlarm's disclaimer | Stored as the provider's notice. The UI shows it with warnings, and the `get_weather_alerts` tool returns it. |
| Redistribute with an average delay under 5 minutes | The feed is polled every 3 minutes. Events go out in the same transaction that stores a change, so the delay is the poll interval plus delivery. Keep Pulse and webhook receivers healthy: a backlog in the outbox adds to the delay. |

- **Embedded warning areas.** Cirrus embeds MeteoAlarm's EMMA_ID geocodes
  (release `MeteoAlarm_Geocodes_2026_11_13.json` and its aliases file
  `MeteoAlarm_Geocodes-Aliases_2026_11_13.csv`, published by EUMETNET –
  MeteoAlarm) to tell which warning areas contain a location. The aliases
  give each area's NUTS2, NUTS3 and FIPS codes too, because warnings of
  several countries (such as BE, BG, FR, HU, IE) carry only those. A
  warning matches by (type, code): a NUTS3 code never matches an EMMA_ID.
  - The polygons are simplified to about 300 m with `scripts/geocodes`
    and stored in `internal/provider/meteoalarm/geocodes.json.gz`
    (about 600 KB). Regenerate it from a newer release the same way (the
    command is in the header of `scripts/geocodes/main.go`); the same
    inputs give the same bytes.
  - The areas are matching data only. Warnings still come from the feed.
- **What counts as cancelled.** Only the issuer can cancel a warning,
  with a Cancel message or an all-clear update.
  - A warning that disappears from the feed stays in force through a
    grace period. After that it is marked `withdrawn`, which records only
    that the feed stopped carrying it.
  - Events and the UI keep `withdrawn` apart from `cancelled`.
  - See [event model](event-model.md#warnings).

## What remains your responsibility

- Accept MET Norway's terms personally before you enable it, and set a
  real contact.
- Use an Open-Meteo key or your own instance if your use is commercial.
- Apply CC BY-SA 4.0 to anything you publish that is derived from
  Meteo.lt data.
- Keep MeteoAlarm warnings' issuer, time of issue, original text and
  disclaimer together wherever you forward them, including in
  automations that consume Cirrus's Pulse events or webhooks.
- Keep attribution in anything you build on Cirrus's exports.
- If you add a provider (see [providers](providers.md)), review its
  licence and terms first and record them in its `Info`. Do not copy code
  from other weather applications without checking their licence. For
  example, Breezy Weather is LGPL-3.0; Cirrus's adapters were written
  from the providers' own API documentation.
