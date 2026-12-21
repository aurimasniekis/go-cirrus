# Weather providers

Cirrus collects weather from **providers**. A provider has two layers:

- An **adapter** is code that knows one service, such as Open-Meteo. Adapters live in `internal/provider/<name>` and are listed in `internal/provider/builtin`.
- An **instance** is one configured use of an adapter. It is a row of the `providers` table, with its own endpoint, key, model, rate limit and capabilities.

One adapter can have several instances. Examples:

- two Open-Meteo instances with different models;
- a commercial Open-Meteo instance with an API key, next to the free one.

A location can draw on any number of instances. Its *sources* say which instance is preferred for each capability and which are fallbacks (see [weather-model.md](weather-model.md)).

## Capability matrix

Everything in this table was checked against each provider's API on 2026-12-21. It was not taken from documentation alone. Via Lietuva is the road administration's open data from [eismoinfo.lt](https://eismoinfo.lt/open-data). **N** means native, **D** means derived by Cirrus from other data, and **—** means not available.

| Capability | Open-Meteo | Meteo.lt (LHMT) | MET Norway | MeteoAlarm | Via Lietuva |
|---|---|---|---|---|---|
| Current observation (measured) | — | **N** station, hourly, ~20 min lag | — | — | — |
| Current conditions (modeled) | **N** 15-min | — | — | — | — |
| Hourly forecast | **N** 7 days | **N** 1 h → 3 h → 6 h, ~7 days | **N** 1 h for ~60 h, then 6 h, 10 days | — | — |
| Daily forecast | **N** 10 days | D | D | — | — |
| Precipitation probability | **N** | — | **N** (Nordic model area only) | — | — |
| Historical observations | — | **N** hourly, 10 years | — | — | — |
| Historical modeled (reanalysis) | **N** ERA5, from 1940 | — | — | — | — |
| Forecast issue time | — (retrieval time used) | **N** `forecastCreationTimeUtc` | **N** `meta.updated_at` | — | — |
| Snow depth | **N** modeled | **N** measured | — | — | — |
| Air quality and pollen | **N** (pollen: Europe) | — | — | — | — |
| UV index | **N** | — | **N** clear-sky, first 60 h | — | — |
| Official warnings | — | — (use MeteoAlarm) | MetAlerts: Norway only, not implemented | **N** CAP, 38 countries | — |
| Stations / forecast places | — | **N** 52 stations, 2,444 places | — | **N** warning areas (EMMA_ID, with NUTS2, NUTS3 and FIPS aliases) | — |
| Location search | **N** | — | — | — | — |
| Nearby readings | — | **N** river and lake gauges: water level and temperature, hourly | — | — | **N** road weather stations: road surface, friction, visibility, every 10 min |
| Credentials | none (free, non-commercial); optional key | none | none (terms must be accepted) | none | none |
| Licence | CC BY 4.0 | CC BY-SA 4.0 | NLOD 2.0 / CC BY 4.0 | CC BY 4.0 equivalent + terms | CC BY 4.0 |

### Time conventions of each provider

Cirrus stores an accumulation (precipitation, the gust maximum and similar values) on the point at the **end** of its period. This is the convention of Open-Meteo and of most weather models. The adapters convert each provider's convention to this one:

- **Open-Meteo:** already ends at the time stamp. No change.
- **MET Norway:** `next_1_hours` and `next_6_hours` look *forward* from their time stamp. The adapter moves each block to the next time stamp.
- **Meteo.lt:** the documentation does not say which way a step points. Cirrus assumes each step ends at its time stamp. This is documented in the adapter and has not been verified.

## Provider-specific obligations

These are summarized here. The full text is in [data-licensing.md](data-licensing.md).

- **MET Norway:** a person must read and accept the terms of service before the instance is used. Cirrus records who accepted them and when. Every request carries a User-Agent with a contact address (Settings → General → Contact), sends coordinates with at most 4 decimals, and never re-requests before `Expires`.
- **MeteoAlarm:** wherever warnings are shown, show the issuing service, the time of issue, a link to meteoalarm.org and MeteoAlarm's disclaimer. Keep the original text. Redistribute within minutes. Cirrus polls every 3 minutes.
- **Meteo.lt:** credit LHMT wherever its data appears. Data adapted from it and shared onward stays under CC BY-SA 4.0.
- **Open-Meteo:** the free API is for non-commercial use. Commercial deployments need a key, which is set on the instance.
- **Via Lietuva:** credit "© AB Via Lietuva, eismoinfo.lt" wherever its road readings appear (CC BY 4.0).

### Nearby readings

Road weather stations and river gauges measure the road or the river, not the weather of a place. Cirrus keeps their readings apart from observations: they never fill a location's current conditions, its history or a forecast comparison. A location shows the sensors within 10 km (the API and MCP tool take up to 25 km) with how far and in which direction each one is, its latest reading and, for rivers, the change over 24 hours.

- **Which sensors.** Once a day Cirrus refreshes each provider's sensor list. It asks for and keeps readings only of sensors within 25 km of a saved location that collects nearby readings from that provider. Temporary locations (MCP questions about a point) do not.
- **Road stations.** One request returns every station, every 10 minutes. Cirrus maps the surface states it has seen (dry, damp, wet) and the winter ones (slush, snow, ice, frost) from Via Lietuva's Lithuanian words. Words it does not know are kept as the provider wrote them. The feed's precipitation amount is left out: its unit and period are not documented.
- **River gauges.** One request per gauge near a location, hourly. The water level is in centimetres against the gauge's own zero, not above sea level, so levels of two gauges cannot be compared, only each gauge with itself. Water temperature is absent while the river is frozen.
- **Retention.** Readings follow the observations retention (**Settings → Retention**).
- **Existing installations.** Via Lietuva is added to new installations. On an existing one, add it under Settings → Providers. Meteo.lt instances pick up the gauges by themselves.

## Adding a provider

Adding a provider takes four steps and needs no change elsewhere in Cirrus. Scheduling, storage, source selection, freshness, the API, MCP tools and the UI all work from what the adapter declares.

### 1. Write the adapter

Create `internal/provider/<name>/<name>.go`. Its `Adapter` value implements `provider.Adapter`:

```go
type Adapter struct{}

func (Adapter) Info() provider.Info                         { /* what it is, what it can do */ }
func (Adapter) Open(d provider.Deps) (provider.Client, error) { return &Client{d: d}, nil }
```

`Info` declares:

- **`Type`:** a stable name stored in the database. Never rename it.
- **Description:** name, website, terms, attribution and licence.
- **`Credentials`:** none, optional or required.
- **`Limits`:** the request rate, burst and minimum cache time that the provider's terms allow.
- **`Covers`:** where the provider has data.
- **`Capabilities`:** one `CapabilitySpec` per capability:
  - its mode (native, derived or separate);
  - the classification of its data (observed, modeled current, forecast, reanalysis and so on);
  - how often to collect it;
  - how long its data counts as fresh and as stale.
- **`Rank`:** optional. Its default priority among providers of the same capability.

The `Client` implements `Check(ctx) error` and one **reader interface** per capability:

| Capability | Interface |
|---|---|
| current_observation, current_modeled | `CurrentReader` |
| hourly_forecast, daily_forecast | `ForecastReader` (daily may be derived with `weather.DeriveDaily`) |
| historical_observations | `ObservationReader` |
| historical_modeled | `HistoryReader` |
| air_quality, pollen | `AirQualityReader` |
| weather_alerts | `AlertReader` (with `RegionLister` if areas are coded) |
| weather_stations | `StationLister` (and `PlaceLister` for forecast places) |
| location_search | `PlaceSearcher` |

Rules for the client:

- **Always fetch through `d.Fetch`.** Never use `http.Get`. The fetch layer applies:
  - the SSRF policy;
  - the User-Agent;
  - HTTP caching and conditional requests;
  - deduplication of concurrent requests;
  - per-instance rate limits and the cooldown after a 429;
  - error classification;
  - removal of the query string (and with it any API key) from errors.
- **Return canonical units:** °C, m/s, mm, cm, hPa, m and %.
- **Leave a value out of `Values` when it is missing.** Never store 0 for a missing value.
- **Times are UTC.** Accumulations end at the point's `Time`. Set `IntervalSeconds`.
- **Map provider condition codes to `weather.Condition`.** Keep the original code in `ConditionCode`. An unknown code maps to `ConditionUnknown`; never guess.
- **Set `IssuedAt`** on forecasts when the provider publishes an issue time.
- **Keep warning text exactly as issued**, in every language.
- **Treat everything the provider sends as untrusted data.**

### 2. Test it with recorded responses

- Save real responses in `internal/provider/<name>/testdata/`.
- Test against them with `providertest.Open`, which serves your handler instead of the network.
- Add a `TestLive` using `providertest.Live`. It runs only with `CIRRUS_LIVE=1`.

Tests that run with recorded data verify parsing only. Only `TestLive` shows that the integration works.

### 3. Register it

Append `<name>.Adapter{}` to `Adapters()` in `internal/provider/builtin/builtin.go`. List it in `Seeded()` only if it needs no key and no acceptance of terms.

### 4. Run the contract test

```
go test ./internal/provider/...
```

`TestContract` runs `providertest.Contract` on every registered adapter. It checks that:

- the type name is valid;
- attribution and licence are present;
- the default endpoint is https;
- the rate limits are set;
- every declared capability has a reader;
- each collected capability has an interval, a classification and consistent freshness windows;
- ranks name only declared capabilities.

The new provider then appears under **Settings → Providers**, ready to be added as an instance.
