# Weather model

This page defines how Cirrus represents weather: metrics, units, time,
where each value comes from, how fresh it is, and how sources are chosen,
summarised, compared and scored. The API, MCP tools, events and exports all
use these definitions.

## Principles

1. **A missing value is unknown, never zero.**
   - In Go, values are a `map[Metric]float64`, and an absent key means
     unknown.
   - In JSON, an unknown value is either absent or `null`.
   - In CSV, it is an empty cell.
   - "0 mm" means a provider said zero.
2. **Every value has provenance.** It records:
   - the provider (and station, if any) that supplied it;
   - its classification (measured, modeled, forecast…);
   - the time it is valid for;
   - when it was retrieved;
   - how fresh it is.
3. **Incompatible data is never blended.**
   - Forecasts from different providers are shown side by side
     (`compare`), never averaged.
   - In current conditions, a metric the primary source lacks may be
     filled in from the next source, but each value keeps its own
     provider and classification.
4. **Canonical storage, presentation at the edge.** Values are stored and
   compared in canonical units, and converted only when answered.
5. **Local days are real local days.** "Today" and daily summaries use the
   location's IANA time zone, including 23- and 25-hour days at DST
   changes.

## Metrics

Each metric has:

- a **quantity**, which determines its unit;
- a **kind**, which determines how it combines over time;
- a **scope**, which determines where it appears.

`GET /api/v1/metrics` and the `list_providers` tool list them all.

| Kind | Meaning | Examples | Aggregates as |
|---|---|---|---|
| `instant` | A value at a moment | temperature, humidity, pressure_msl, wind_speed, cloud_cover, visibility, snow_depth | min / max / mean |
| `accumulation` | A total over the period **ending** at the time | precipitation, rain, snowfall, sunshine_duration | sum |
| `probability` | A chance (%) for the period | precipitation_probability, thunder_probability | max |
| `extreme` | A maximum within the period | wind_gust | max |
| `angle` | A direction in degrees | wind_direction | vector mean |

| Scope | Where it appears |
|---|---|
| `point` | Observations and hourly forecasts, e.g. temperature, precipitation, wind_gust, uv_index |
| `daily` | Daily forecasts and summaries, e.g. temperature_min/max/mean, precipitation_sum, precipitation_hours, wind_gust_max, sunshine_duration_sum, daylight_duration |
| `air` | Air quality and pollen, e.g. european_aqi, us_aqi, pm2_5, pm10, ozone, birch_pollen, grass_pollen |
| `sensor` | Readings of sensors near a location, never a location's own values: road_surface_temperature, road_freezing_point, road_friction (0–1), water_level (cm against the gauge's zero), water_temperature. Road stations also report point metrics (temperature, dew_point, visibility, wind) |

## Units

| Quantity | Canonical | Metric preset | Imperial preset |
|---|---|---|---|
| Temperature | °C | °C | °F |
| Speed | m/s | m/s (km/h selectable) | mph |
| Precipitation | mm | mm | in |
| Snow | cm | cm | in |
| Pressure | hPa | hPa | inHg |
| Distance | m | km | mi |

- **Where the presets apply.**
  - The display preset is set under **Settings → Units**. Each quantity
    can also be chosen on its own.
  - The API and MCP tools accept `units=metric|imperial|canonical` per
    request.
  - Rules, accuracy scores and stored data always use canonical units.
- **Units on events.** Events and webhooks carry canonical units, so
  automations do not depend on someone's display preference.

## Time

- **Stored times.** Times are stored as UTC milliseconds and answered as
  RFC 3339.
- **Accumulations.** A value at time *t* covers the period **ending** at
  *t*. For example, precipitation at 14:00 from an hourly source is the
  rain between 13:00 and 14:00. Providers that label periods by their
  start are shifted when they are read.
- **Local day boundaries.** A local date runs from 00:00 to 24:00 in the
  location's zone.
  - An accumulation ending exactly at 00:00 belongs to the **previous**
    day.
  - An instant at 00:00 belongs to its own date.
  - `weather.DayBounds`, `weather.LocalDate` and `weather.Dates` implement
    this. Their tests cover the DST changes in Europe/Vilnius.
- **Sun times.** Sunrise, sunset, daylight and twilight are computed
  locally (NOAA algorithm), so they need no provider. Polar day and night
  are reported as such.

## Classification

| Classification | Meaning | Used as ground truth |
|---|---|---|
| `observed` | Measured by a station (Meteo.lt) | **Yes** |
| `modeled_current` | A model's estimate of now (Open-Meteo "current") | No |
| `forecast` | A forecast for a future time | No |
| `nowcast` | A short-range extrapolation | No |
| `reanalysis` | Modeled history (Open-Meteo archive, ERA5) | No |
| `derived` | Computed by Cirrus, e.g. MET Norway days from hours, or daily summaries | Inherits from its inputs |
| `climate_normal` | A long-term average | No |

- **Accuracy truth.** Accuracy scoring uses only `observed` data as truth.
  A location without a measuring station gets no accuracy scores, and the
  API says so rather than scoring against a model.

## Freshness

Each provider capability declares how long its data stays **fresh** and
then **stale**.

| State | Meaning |
|---|---|
| `fresh` | Within the expected update interval |
| `stale` | Late, but still usable (shown with a warning) |
| `expired` | Too old to use for "now" (kept for history) |
| `unavailable` | Nothing collected |

Answers report the freshness of each value and of the whole answer. When
the primary source is stale or expired and a fallback is fresh, the
fallback is used and the answer lists both sources, with `used` set on the
one that supplied values. Freshness is computed from the time the data is
valid for (an observation's time, a forecast's issue or retrieval time),
not from when Cirrus last asked.

## Locations and source selection

- **What a location has.** A location has coordinates, an IANA zone, a
  country, and a privacy level:
  - `exact`;
  - `approximate`: coordinates are rounded to 0.01°, about 1 km, outside
    management;
  - `private`: coordinates are never shown outside management.
- **Saved and temporary locations.**
  - **Saved** locations are managed in the UI, API or Terraform.
  - **Temporary** locations are created when a permitted MCP client asks
    about arbitrary coordinates. Those coordinates are snapped to 0.01°.
    A temporary location expires after **Settings → Collection →
    Temporary hours**, and its data is deleted a week later.
- **Bindings.**
  - For each provider, a location is bound to a place, station or
    warning region.
  - Bindings are chosen automatically: the nearest Meteo.lt station
    within the configured distance, the Meteo.lt forecast place, and the
    MeteoAlarm region (EMMA_ID) from embedded geocodes.
  - You can pin a binding by hand. Automatic bindings follow providers
    added later.
- **Sources.** For each capability (`current_observation`,
  `hourly_forecast`, `historical_observations`, `air_quality`…) a location
  lists provider slugs in order of preference.
  - Providers that are not listed follow, ranked by their own fitness for
    the capability. For example, Meteo.lt ranks first for observations in
    Lithuania, and Open-Meteo ranks first for history.
  - Current conditions prefer fresh over stale data, and measured over
    modeled data.
  - A forecast answer uses the first source with a usable forecast.
    Metrics that source has at no hour (or no day) are filled in from the
    location's next sources, in order. For example, Meteo.lt gives no
    precipitation probability, so Open-Meteo's is used. Filled values join
    only at the same time and the same step length (the same local date
    for days), and the first source that has a metric supplies all of it.
    The answer lists each filled metric under `supplements` with its
    source and credits that source. Rules attribute a condition to the
    provider whose values it read. A value the answering source has is
    never replaced, and values are never averaged. Parts of a total the
    answering source gives are never filled in: with Meteo.lt's
    precipitation, Open-Meteo's rain and snowfall stay out.
  - Comparisons use every source.

## Collection

The collector plans one job for each combination of provider, capability
and scope:

- a location, for forecasts and observations;
- a country, for warnings;
- the provider itself, for station lists.

Jobs run at the capability's interval with jitter, back off on failure,
and honour provider rate limits and cache lifetimes. Each attempt is
logged with its outcome (`ok`, `unchanged`, `error`, `rate_limited`,
`skipped`) and duration.

Stored data:

- **Observations.** One row per location, provider, station, time and
  classification.
  - A revised value replaces the earlier one for the same time, and keeps
    its first retrieval time.
- **Forecast snapshots.** Each retrieval of a forecast whose content
  changed is kept as a snapshot.
  - Snapshots are spaced at least **Settings → Collection → Snapshot
    spacing** apart: within that time, a newer fetch replaces the latest
    snapshot.
  - Each snapshot has hourly and daily rows. The past forecasts that
    accuracy and "how has tomorrow's forecast changed" need come from
    these.
- **Daily summaries.** These are computed from observations for each
  local day, with counts of the hours they cover, so a day with gaps is
  marked rather than silently averaged.
- **Backfills.** These fetch past observations or reanalysis one day (or
  week) at a time, within the provider's limits, and can be resumed and
  cancelled.

## Comparison and history

- `compare` lines up the latest forecast of every provider for a metric,
  hour by hour, with the spread (min to max) at each hour. A provider
  without a value at an hour shows `null`, which never counts as zero.
- `history` answers observations at hourly or daily resolution, preferring
  measured data. Each value says whether it was measured or modeled.
- `statistics` gives the min, max, mean and sum over a period, and counts
  of wet, frost, ice, warm and hot days. It lists missing dates.
- `forecast-at` shows the forecast as a provider made it at a past moment,
  taken from the snapshot current then.
- `forecast changes` compares the latest snapshot with an older one,
  metric by metric. It reports the largest and mean change and the hours
  that moved beyond a threshold.

## Accuracy

- **Pairing.** Forecasts from stored snapshots are paired with measured
  observations, hour by hour, at the same location.
  - Pairs are grouped by lead time: 0–24 h, 24–48 h, 48–72 h, 72–120 h and
    120–240 h.
  - Only hours whose observations exist are scored. The answer reports
    the number of pairs, and notes when there is no measured truth.
- **Scores.**
  - **MAE** is the mean absolute error.
  - **Bias** is the mean of forecast minus observed; a positive value
    means forecasts run high.
  - **RMSE** is the root mean square error.
  - **Brier** scores precipitation probability against whether it rained
    (observed precipitation ≥ 0.1 mm in the hour). 0 is perfect, and a
    constant 50% scores 0.25.

## Warnings

- **Source.** Official warnings come from MeteoAlarm's CAP feeds, per
  country. They are matched to locations by warning region (EMMA_ID) and,
  where present, by polygon.
  - **A warning covers a location only when one of its areas does.** Its
    area's EMMA_ID must be one of the location's warning areas, or the
    location must lie inside one of its polygons. Other geocodes (NUTS,
    WARNCELLID) are not compared.
  - **A warning of another country's feed never covers a location.** A
    German warning cannot attach to Kaunas.
  - **A warning with no EMMA_ID and no polygon matches nothing**, never "the
    whole country"; Cirrus logs it. (`country` remains a possible match
    value only for links stored by older versions, which are dropped when
    Cirrus starts.)
  - **Marine areas** (such as South Eastern Baltic or the Curonian Lagoon)
    follow the same rule: they cover only locations inside their geometry,
    not an inland city tens of kilometres away.
  - The home page lists, for the chosen location, only the warnings that
    cover it.
- **Lifecycle.** A warning is `upcoming` before its onset, `active` until
  it expires, then `expired`. An issuer's message can also make it
  `ended`, `cancelled`, `superseded` or `withdrawn`.
  - Updates in the same thread replace earlier messages, and the history
    keeps every change.
  - **A warning missing from the feed is not cancelled.** Feeds drop
    entries for many reasons.
    - The warning stays in force through a grace period (**Settings →
      Collection → Missing warning grace**).
    - After that it becomes `withdrawn`: it is no longer in force, and
      its status says only that the feed stopped carrying it, never that
      the issuer cancelled it.
    - If the feed carries it again, it is restored.
- **Text.** Warning text is kept verbatim in every language the feed
  provides. See [data licensing](data-licensing.md#meteoalarm-eumetnet)
  for the obligations.

## Rules

A rule is the owner's own condition on the weather, such as "precipitation
probability ≥ 70% in the next 2 hours" or "gusts over 20 m/s tomorrow". It
is never an official warning.

- **Definition.** A rule has:
  - 1–10 conditions, matched with `all` or `any`;
  - for each condition:
    - a **source**: `current`, `forecast`, `daily` or `alerts`;
    - a metric;
    - an operator: `gt`, `gte`, `lt`, `lte`, `eq`, `neq`, `between` or
      `outside`;
    - a value in a stated unit, converted to canonical;
    - for forecasts, an aggregation over a window of hours (`max`, `min`,
      `sum`, `mean`, `any`).
  - Alert conditions match a minimum severity and alert types instead.
- **States.** `unknown` → `inactive` → `pending` → `active`.
  - A condition must hold for **for_minutes** before the rule becomes
    active.
  - **Hysteresis** widens the threshold while resolving, so a value that
    hovers at the threshold does not flap.
  - **Cooldown** keeps a resolved rule from triggering again too soon.
  - **max_age_minutes** treats older input as unknown.
- **Unknown is not false.** When data is missing or too old, the result is
  unknown. An active rule stays active on unknown, so a provider outage
  never causes a false "resolved". An inactive rule stays inactive.
- **Testing.** `POST /api/v1/rules/test` evaluates a definition against
  current data and reports what would happen, without changing state or
  publishing anything.
- **Events.** A rule publishes only when it triggers or resolves, and
  only if the rule has `publish` set.
