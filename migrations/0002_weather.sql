-- The weather domain. Times are Unix milliseconds in UTC; dates are local
-- calendar days of the location, YYYY-MM-DD. Values are in canonical units
-- (°C, m/s, mm, cm, hPa, m, %): a NULL value is unknown, never zero.
--
-- The metric columns of observations, forecast_hourly, forecast_daily,
-- daily_summaries and air_quality follow the registry of package weather;
-- a test fails when they differ.

-- Configured instances of provider adapters. A provider's secret (API key)
-- is sealed apart and never returned.
CREATE TABLE providers (
    id                   TEXT PRIMARY KEY,
    slug                 TEXT NOT NULL UNIQUE,
    type                 TEXT NOT NULL,
    name                 TEXT NOT NULL,
    enabled              INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    config               TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(config)),
    secret               BLOB,
    secret_hint          TEXT NOT NULL DEFAULT '',
    terms_accepted_at    INTEGER NOT NULL DEFAULT 0,
    terms_accepted_by    TEXT NOT NULL DEFAULT '',
    health               TEXT NOT NULL DEFAULT 'unknown' CHECK (health IN ('unknown', 'ok', 'degraded', 'failing')),
    last_success_at      INTEGER NOT NULL DEFAULT 0,
    last_error           TEXT NOT NULL DEFAULT '',
    last_error_at        INTEGER NOT NULL DEFAULT 0,
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    created_at           INTEGER NOT NULL,
    updated_at           INTEGER NOT NULL,
    version              INTEGER NOT NULL DEFAULT 1
) STRICT;

-- Places weather is collected for. A removed location keeps its history:
-- removed_at hides it, and creating one with its slug brings it back.
CREATE TABLE locations (
    id          TEXT PRIMARY KEY,
    slug        TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    latitude    REAL NOT NULL CHECK (latitude BETWEEN -90 AND 90),
    longitude   REAL NOT NULL CHECK (longitude BETWEEN -180 AND 180),
    elevation   REAL,
    timezone    TEXT NOT NULL,
    country     TEXT NOT NULL DEFAULT '',
    admin       TEXT NOT NULL DEFAULT '',
    kind        TEXT NOT NULL DEFAULT 'saved' CHECK (kind IN ('saved', 'temporary')),
    -- privacy: exact coordinates may be shown; approximate: rounded to about
    -- 1 km outside the management UI; private: never shown outside it.
    privacy     TEXT NOT NULL DEFAULT 'approximate' CHECK (privacy IN ('exact', 'approximate', 'private')),
    tags        TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tags)),
    collect     INTEGER NOT NULL DEFAULT 1 CHECK (collect IN (0, 1)),
    -- sources: per capability, the providers in order of preference.
    sources     TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(sources)),
    -- collection: per provider, the capabilities collected ({} = defaults).
    collection  TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(collection)),
    position    INTEGER NOT NULL DEFAULT 0,
    expires_at  INTEGER NOT NULL DEFAULT 0,
    removed_at  INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    version     INTEGER NOT NULL DEFAULT 1
) STRICT;

-- Other slugs a location answers to, such as an old one after a rename.
CREATE TABLE location_aliases (
    alias       TEXT PRIMARY KEY,
    location_id TEXT NOT NULL REFERENCES locations (id) ON DELETE CASCADE
) STRICT;
CREATE INDEX location_aliases_location ON location_aliases (location_id);

-- What a provider calls a location: its forecast place, observation station
-- or warning regions. auto bindings are chosen by distance and refreshed;
-- manual ones stay.
CREATE TABLE location_bindings (
    location_id TEXT NOT NULL REFERENCES locations (id) ON DELETE CASCADE,
    provider_id TEXT NOT NULL REFERENCES providers (id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('place', 'station', 'region')),
    code        TEXT NOT NULL,
    name        TEXT NOT NULL DEFAULT '',
    latitude    REAL,
    longitude   REAL,
    distance_m  REAL,
    auto        INTEGER NOT NULL DEFAULT 1 CHECK (auto IN (0, 1)),
    updated_at  INTEGER NOT NULL,
    PRIMARY KEY (location_id, provider_id, kind, code)
) STRICT;

-- Stations and forecast places of providers that name them, refreshed daily.
CREATE TABLE provider_sites (
    provider_id TEXT NOT NULL REFERENCES providers (id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('place', 'station')),
    code        TEXT NOT NULL,
    name        TEXT NOT NULL,
    latitude    REAL NOT NULL,
    longitude   REAL NOT NULL,
    elevation   REAL,
    country     TEXT NOT NULL DEFAULT '',
    admin       TEXT NOT NULL DEFAULT '',
    updated_at  INTEGER NOT NULL,
    PRIMARY KEY (provider_id, kind, code)
) STRICT;

-- One periodic collection: a capability of a provider for a scope, which is
-- a location ID or country:<ISO code> for warnings.
CREATE TABLE collection_jobs (
    id                   TEXT PRIMARY KEY,
    provider_id          TEXT NOT NULL REFERENCES providers (id) ON DELETE CASCADE,
    capability           TEXT NOT NULL,
    scope                TEXT NOT NULL,
    location_id          TEXT NOT NULL DEFAULT '',
    interval_s           INTEGER NOT NULL,
    next_run_at          INTEGER NOT NULL DEFAULT 0,
    last_run_at          INTEGER NOT NULL DEFAULT 0,
    last_success_at      INTEGER NOT NULL DEFAULT 0,
    last_data_at         INTEGER NOT NULL DEFAULT 0,
    last_outcome         TEXT NOT NULL DEFAULT '',
    last_error           TEXT NOT NULL DEFAULT '',
    consecutive_failures INTEGER NOT NULL DEFAULT 0,
    created_at           INTEGER NOT NULL,
    UNIQUE (provider_id, capability, scope)
) STRICT;
CREATE INDEX collection_jobs_due ON collection_jobs (next_run_at);
CREATE INDEX collection_jobs_location ON collection_jobs (location_id);

CREATE TABLE collection_attempts (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    job_id      TEXT NOT NULL REFERENCES collection_jobs (id) ON DELETE CASCADE,
    started_at  INTEGER NOT NULL,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    outcome     TEXT NOT NULL CHECK (outcome IN ('ok', 'unchanged', 'error', 'rate_limited', 'skipped')),
    status      INTEGER NOT NULL DEFAULT 0,
    records     INTEGER NOT NULL DEFAULT 0,
    error       TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX collection_attempts_job ON collection_attempts (job_id, started_at);
CREATE INDEX collection_attempts_started ON collection_attempts (started_at);

-- Requests to fetch past data, worked through a day at a time.
CREATE TABLE backfills (
    id          TEXT PRIMARY KEY,
    location_id TEXT NOT NULL REFERENCES locations (id) ON DELETE CASCADE,
    provider_id TEXT NOT NULL REFERENCES providers (id) ON DELETE CASCADE,
    capability  TEXT NOT NULL,
    from_date   TEXT NOT NULL,
    to_date     TEXT NOT NULL,
    next_date   TEXT NOT NULL,
    status      TEXT NOT NULL CHECK (status IN ('pending', 'running', 'done', 'failed', 'cancelled')),
    days_done   INTEGER NOT NULL DEFAULT 0,
    days_total  INTEGER NOT NULL,
    records     INTEGER NOT NULL DEFAULT 0,
    error       TEXT NOT NULL DEFAULT '',
    created_by  TEXT NOT NULL DEFAULT '',
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL
) STRICT;
CREATE INDEX backfills_status ON backfills (status, created_at);

-- Measured (observed), modeled current and reanalysis conditions. A value
-- that a provider corrects later replaces the row and counts a revision.
CREATE TABLE observations (
    location_id      TEXT NOT NULL,
    provider_id      TEXT NOT NULL,
    classification   TEXT NOT NULL CHECK (classification IN ('observed', 'modeled_current', 'reanalysis', 'derived')),
    station          TEXT NOT NULL DEFAULT '',
    observed_at      INTEGER NOT NULL,
    interval_s       INTEGER NOT NULL DEFAULT 0,
    model            TEXT NOT NULL DEFAULT '',
    condition        TEXT NOT NULL DEFAULT '',
    condition_code   TEXT NOT NULL DEFAULT '',
    condition_text   TEXT NOT NULL DEFAULT '',
    temperature                    REAL,
    apparent_temperature           REAL,
    dew_point                      REAL,
    humidity                       REAL,
    pressure_msl                   REAL,
    surface_pressure               REAL,
    cloud_cover                    REAL,
    visibility                     REAL,
    wind_speed                     REAL,
    wind_gust                      REAL,
    wind_direction                 REAL,
    precipitation                  REAL,
    rain                           REAL,
    snowfall                       REAL,
    snow_depth                     REAL,
    precipitation_probability      REAL,
    thunder_probability            REAL,
    uv_index                       REAL,
    sunshine_duration              REAL,
    solar_radiation                REAL,
    is_day                         REAL,
    retrieved_at     INTEGER NOT NULL,
    revision         INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY (location_id, provider_id, classification, station, observed_at)
) STRICT, WITHOUT ROWID;
CREATE INDEX observations_time ON observations (location_id, observed_at);

-- A forecast as it was issued. A fetch identical to the latest snapshot only
-- moves last_seen_at; one within the snapshot spacing replaces the latest.
CREATE TABLE forecast_snapshots (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    location_id  TEXT NOT NULL,
    provider_id  TEXT NOT NULL,
    model        TEXT NOT NULL DEFAULT '',
    issued_at    INTEGER NOT NULL DEFAULT 0,
    -- created_at is the first retrieval of the snapshot, which spacing
    -- counts from; retrieved_at the latest that changed its content.
    created_at   INTEGER NOT NULL,
    retrieved_at INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    content_hash TEXT NOT NULL,
    first_valid  INTEGER NOT NULL DEFAULT 0,
    last_valid   INTEGER NOT NULL DEFAULT 0,
    hourly_count INTEGER NOT NULL DEFAULT 0,
    daily_count  INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX forecast_snapshots_latest ON forecast_snapshots (location_id, provider_id, retrieved_at);

CREATE TABLE forecast_hourly (
    snapshot_id      INTEGER NOT NULL REFERENCES forecast_snapshots (id) ON DELETE CASCADE,
    valid_at         INTEGER NOT NULL,
    interval_s       INTEGER NOT NULL DEFAULT 3600,
    condition        TEXT NOT NULL DEFAULT '',
    condition_code   TEXT NOT NULL DEFAULT '',
    temperature                    REAL,
    apparent_temperature           REAL,
    dew_point                      REAL,
    humidity                       REAL,
    pressure_msl                   REAL,
    surface_pressure               REAL,
    cloud_cover                    REAL,
    visibility                     REAL,
    wind_speed                     REAL,
    wind_gust                      REAL,
    wind_direction                 REAL,
    precipitation                  REAL,
    rain                           REAL,
    snowfall                       REAL,
    snow_depth                     REAL,
    precipitation_probability      REAL,
    thunder_probability            REAL,
    uv_index                       REAL,
    sunshine_duration              REAL,
    solar_radiation                REAL,
    is_day                         REAL,
    PRIMARY KEY (snapshot_id, valid_at)
) STRICT, WITHOUT ROWID;

CREATE TABLE forecast_daily (
    snapshot_id      INTEGER NOT NULL REFERENCES forecast_snapshots (id) ON DELETE CASCADE,
    date             TEXT NOT NULL,
    condition        TEXT NOT NULL DEFAULT '',
    condition_code   TEXT NOT NULL DEFAULT '',
    sunrise          INTEGER,
    sunset           INTEGER,
    derived          INTEGER NOT NULL DEFAULT 0 CHECK (derived IN (0, 1)),
    coverage         REAL NOT NULL DEFAULT 1,
    temperature_min                REAL,
    temperature_max                REAL,
    temperature_mean               REAL,
    apparent_temperature_min       REAL,
    apparent_temperature_max       REAL,
    precipitation_sum              REAL,
    rain_sum                       REAL,
    snowfall_sum                   REAL,
    precipitation_hours            REAL,
    precipitation_probability_max  REAL,
    wind_speed_max                 REAL,
    wind_gust_max                  REAL,
    wind_direction_dominant        REAL,
    uv_index_max                   REAL,
    sunshine_duration_sum          REAL,
    daylight_duration              REAL,
    humidity_mean                  REAL,
    pressure_mean                  REAL,
    PRIMARY KEY (snapshot_id, date)
) STRICT, WITHOUT ROWID;

-- Days summarized from observations (one provider's data each).
CREATE TABLE daily_summaries (
    location_id      TEXT NOT NULL,
    provider_id      TEXT NOT NULL,
    date             TEXT NOT NULL,
    classification   TEXT NOT NULL,
    condition        TEXT NOT NULL DEFAULT '',
    coverage         REAL NOT NULL DEFAULT 0,
    hours            INTEGER NOT NULL DEFAULT 0,
    temperature_min                REAL,
    temperature_max                REAL,
    temperature_mean               REAL,
    apparent_temperature_min       REAL,
    apparent_temperature_max       REAL,
    precipitation_sum              REAL,
    rain_sum                       REAL,
    snowfall_sum                   REAL,
    precipitation_hours            REAL,
    precipitation_probability_max  REAL,
    wind_speed_max                 REAL,
    wind_gust_max                  REAL,
    wind_direction_dominant        REAL,
    uv_index_max                   REAL,
    sunshine_duration_sum          REAL,
    daylight_duration              REAL,
    humidity_mean                  REAL,
    pressure_mean                  REAL,
    computed_at      INTEGER NOT NULL,
    PRIMARY KEY (location_id, provider_id, date)
) STRICT, WITHOUT ROWID;

CREATE TABLE air_quality (
    location_id      TEXT NOT NULL,
    provider_id      TEXT NOT NULL,
    valid_at         INTEGER NOT NULL,
    classification   TEXT NOT NULL,
    european_aqi                   REAL,
    us_aqi                         REAL,
    pm2_5                          REAL,
    pm10                           REAL,
    nitrogen_dioxide               REAL,
    ozone                          REAL,
    sulphur_dioxide                REAL,
    carbon_monoxide                REAL,
    alder_pollen                   REAL,
    birch_pollen                   REAL,
    grass_pollen                   REAL,
    mugwort_pollen                 REAL,
    olive_pollen                   REAL,
    ragweed_pollen                 REAL,
    retrieved_at     INTEGER NOT NULL,
    PRIMARY KEY (location_id, provider_id, valid_at)
) STRICT, WITHOUT ROWID;

-- Official warnings, kept as issued: raw holds the provider's original.
CREATE TABLE weather_alerts (
    id                TEXT PRIMARY KEY,
    provider_id       TEXT NOT NULL,
    provider_alert_id TEXT NOT NULL,
    thread_id         TEXT NOT NULL,
    country           TEXT NOT NULL DEFAULT '',
    status            TEXT NOT NULL CHECK (status IN ('upcoming', 'active', 'expired', 'ended', 'cancelled', 'superseded', 'withdrawn')),
    msg_type          TEXT NOT NULL DEFAULT '',
    sender            TEXT NOT NULL DEFAULT '',
    authority         TEXT NOT NULL DEFAULT '',
    event             TEXT NOT NULL DEFAULT '',
    headline          TEXT NOT NULL DEFAULT '',
    description       TEXT NOT NULL DEFAULT '',
    instruction       TEXT NOT NULL DEFAULT '',
    severity          TEXT NOT NULL DEFAULT 'unknown',
    certainty         TEXT NOT NULL DEFAULT '',
    urgency           TEXT NOT NULL DEFAULT '',
    level             TEXT NOT NULL DEFAULT '',
    type              TEXT NOT NULL DEFAULT '',
    language          TEXT NOT NULL DEFAULT '',
    web               TEXT NOT NULL DEFAULT '',
    sent_at           INTEGER NOT NULL DEFAULT 0,
    effective_at      INTEGER NOT NULL DEFAULT 0,
    onset_at          INTEGER NOT NULL DEFAULT 0,
    expires_at        INTEGER NOT NULL DEFAULT 0,
    areas             TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(areas)),
    translations      TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(translations)),
    references_ids    TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(references_ids)),
    raw               TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(raw)),
    first_seen_at     INTEGER NOT NULL,
    last_seen_at      INTEGER NOT NULL,
    missing_since     INTEGER NOT NULL DEFAULT 0,
    updated_at        INTEGER NOT NULL,
    version           INTEGER NOT NULL DEFAULT 1,
    UNIQUE (provider_id, provider_alert_id)
) STRICT;
CREATE INDEX weather_alerts_status ON weather_alerts (status, expires_at);
CREATE INDEX weather_alerts_thread ON weather_alerts (thread_id);

CREATE TABLE weather_alert_locations (
    alert_id    TEXT NOT NULL REFERENCES weather_alerts (id) ON DELETE CASCADE,
    location_id TEXT NOT NULL,
    match       TEXT NOT NULL CHECK (match IN ('region', 'polygon', 'country')),
    PRIMARY KEY (alert_id, location_id)
) STRICT, WITHOUT ROWID;
CREATE INDEX weather_alert_locations_location ON weather_alert_locations (location_id);

CREATE TABLE weather_alert_history (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    alert_id    TEXT NOT NULL REFERENCES weather_alerts (id) ON DELETE CASCADE,
    at          INTEGER NOT NULL,
    from_status TEXT NOT NULL DEFAULT '',
    to_status   TEXT NOT NULL,
    note        TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX weather_alert_history_alert ON weather_alert_history (alert_id, at);

-- Rules evaluated against the weather of locations.
CREATE TABLE weather_rules (
    id          TEXT PRIMARY KEY,
    slug        TEXT NOT NULL UNIQUE,
    name        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    enabled     INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    locations   TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(locations)),
    definition  TEXT NOT NULL CHECK (json_valid(definition)),
    severity    TEXT NOT NULL DEFAULT 'info' CHECK (severity IN ('info', 'minor', 'moderate', 'severe', 'extreme')),
    publish     INTEGER NOT NULL DEFAULT 1 CHECK (publish IN (0, 1)),
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    version     INTEGER NOT NULL DEFAULT 1
) STRICT;

CREATE TABLE weather_rule_states (
    rule_id           TEXT NOT NULL REFERENCES weather_rules (id) ON DELETE CASCADE,
    location_id       TEXT NOT NULL,
    state             TEXT NOT NULL CHECK (state IN ('unknown', 'inactive', 'pending', 'active', 'resolving')),
    since             INTEGER NOT NULL,
    pending_since     INTEGER NOT NULL DEFAULT 0,
    last_value        REAL,
    last_evaluated_at INTEGER NOT NULL DEFAULT 0,
    last_triggered_at INTEGER NOT NULL DEFAULT 0,
    last_resolved_at  INTEGER NOT NULL DEFAULT 0,
    trigger_count     INTEGER NOT NULL DEFAULT 0,
    details           TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details)),
    PRIMARY KEY (rule_id, location_id)
) STRICT, WITHOUT ROWID;

CREATE TABLE weather_rule_history (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    rule_id     TEXT NOT NULL REFERENCES weather_rules (id) ON DELETE CASCADE,
    location_id TEXT NOT NULL,
    at          INTEGER NOT NULL,
    from_state  TEXT NOT NULL,
    to_state    TEXT NOT NULL,
    value       REAL,
    details     TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details))
) STRICT;
CREATE INDEX weather_rule_history_rule ON weather_rule_history (rule_id, at);
CREATE INDEX weather_rule_history_at ON weather_rule_history (at);

-- MCP clients: tokens in mcp_auth_tokens, locations through grants.
CREATE TABLE mcp_clients (
    id                  TEXT PRIMARY KEY,
    slug                TEXT NOT NULL UNIQUE,
    name                TEXT NOT NULL,
    description         TEXT NOT NULL DEFAULT '',
    enabled             INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    tools               TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(tools)),
    all_locations       INTEGER NOT NULL DEFAULT 0 CHECK (all_locations IN (0, 1)),
    arbitrary_locations INTEGER NOT NULL DEFAULT 0 CHECK (arbitrary_locations IN (0, 1)),
    coordinates         TEXT NOT NULL DEFAULT 'approximate' CHECK (coordinates IN ('exact', 'approximate', 'hidden')),
    history_days        INTEGER NOT NULL DEFAULT 30,
    rate_per_minute     INTEGER NOT NULL DEFAULT 120,
    expires_at          INTEGER NOT NULL DEFAULT 0,
    last_used_at        INTEGER NOT NULL DEFAULT 0,
    request_count       INTEGER NOT NULL DEFAULT 0,
    created_at          INTEGER NOT NULL,
    updated_at          INTEGER NOT NULL,
    version             INTEGER NOT NULL DEFAULT 1
) STRICT;

CREATE TABLE mcp_location_grants (
    client_id   TEXT NOT NULL REFERENCES mcp_clients (id) ON DELETE CASCADE,
    location_id TEXT NOT NULL REFERENCES locations (id) ON DELETE CASCADE,
    created_at  INTEGER NOT NULL,
    PRIMARY KEY (client_id, location_id)
) STRICT, WITHOUT ROWID;

CREATE TABLE mcp_requests (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    at          INTEGER NOT NULL,
    client_id   TEXT NOT NULL,
    tool        TEXT NOT NULL,
    outcome     TEXT NOT NULL,
    status      INTEGER NOT NULL DEFAULT 0,
    duration_ms INTEGER NOT NULL DEFAULT 0,
    request_id  TEXT NOT NULL DEFAULT ''
) STRICT;
CREATE INDEX mcp_requests_client ON mcp_requests (client_id, at);
CREATE INDEX mcp_requests_at ON mcp_requests (at);

CREATE TABLE webhooks (
    id               TEXT PRIMARY KEY,
    slug             TEXT NOT NULL UNIQUE,
    name             TEXT NOT NULL,
    url              TEXT NOT NULL,
    enabled          INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1)),
    locations        TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(locations)),
    event_types      TEXT NOT NULL DEFAULT '[]' CHECK (json_valid(event_types)),
    secret           BLOB NOT NULL,
    secret_hint      TEXT NOT NULL DEFAULT '',
    timeout_s        INTEGER NOT NULL DEFAULT 10,
    max_attempts     INTEGER NOT NULL DEFAULT 8,
    last_status      TEXT NOT NULL DEFAULT '',
    last_delivery_at INTEGER NOT NULL DEFAULT 0,
    created_at       INTEGER NOT NULL,
    updated_at       INTEGER NOT NULL,
    version          INTEGER NOT NULL DEFAULT 1
) STRICT;

CREATE TABLE webhook_deliveries (
    id              TEXT PRIMARY KEY,
    webhook_id      TEXT NOT NULL REFERENCES webhooks (id) ON DELETE CASCADE,
    event_id        TEXT NOT NULL,
    event_type      TEXT NOT NULL,
    payload         BLOB NOT NULL,
    status          TEXT NOT NULL CHECK (status IN ('pending', 'succeeded', 'failed', 'dead')),
    attempts        INTEGER NOT NULL DEFAULT 0,
    next_attempt_at INTEGER NOT NULL,
    response_status INTEGER NOT NULL DEFAULT 0,
    duration_ms     INTEGER NOT NULL DEFAULT 0,
    last_error      TEXT NOT NULL DEFAULT '',
    created_at      INTEGER NOT NULL,
    delivered_at    INTEGER NOT NULL DEFAULT 0,
    UNIQUE (webhook_id, event_id)
) STRICT;
CREATE INDEX webhook_deliveries_due ON webhook_deliveries (status, next_attempt_at);
CREATE INDEX webhook_deliveries_created ON webhook_deliveries (created_at);

CREATE TABLE published_events (
    id          TEXT PRIMARY KEY,
    type        TEXT NOT NULL,
    subject     TEXT NOT NULL,
    location_id TEXT NOT NULL DEFAULT '',
    ref_id      TEXT NOT NULL DEFAULT '',
    summary     TEXT NOT NULL DEFAULT '',
    pulse       TEXT NOT NULL DEFAULT 'skipped' CHECK (pulse IN ('queued', 'skipped')),
    webhooks    INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL
) STRICT;
CREATE INDEX published_events_created ON published_events (created_at);
CREATE INDEX published_events_location ON published_events (location_id, created_at);

-- What was last published about a location's weather, so significant
-- changes are published once (and not again after a restart).
CREATE TABLE location_event_state (
    location_id       TEXT PRIMARY KEY,
    condition         TEXT NOT NULL DEFAULT '',
    precipitating     INTEGER NOT NULL DEFAULT 0 CHECK (precipitating IN (0, 1)),
    condition_at      INTEGER NOT NULL DEFAULT 0,
    precipitation_at  INTEGER NOT NULL DEFAULT 0,
    updated_at        INTEGER NOT NULL
) STRICT;
