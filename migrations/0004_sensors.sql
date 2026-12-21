-- Sensors whose readings Cirrus shows near locations: road weather stations
-- and river gauges. Their readings are extra local numbers (a road's
-- surface, a river's level), never a location's own conditions, so they are
-- kept apart from observations.
CREATE TABLE sensors (
    provider_id TEXT NOT NULL REFERENCES providers (id) ON DELETE CASCADE,
    code        TEXT NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('road', 'river')),
    name        TEXT NOT NULL,
    detail      TEXT NOT NULL DEFAULT '',
    latitude    REAL NOT NULL,
    longitude   REAL NOT NULL,
    updated_at  INTEGER NOT NULL,
    PRIMARY KEY (provider_id, code)
) STRICT;

CREATE INDEX sensors_position ON sensors (latitude, longitude);

-- One reading of a sensor. vals holds canonical values by metric (a missing
-- key is unknown); details holds the reported states and notices.
CREATE TABLE sensor_readings (
    provider_id  TEXT NOT NULL,
    code         TEXT NOT NULL,
    measured_at  INTEGER NOT NULL,
    vals         TEXT NOT NULL CHECK (json_valid(vals)),
    details      TEXT NOT NULL DEFAULT '{}' CHECK (json_valid(details)),
    retrieved_at INTEGER NOT NULL,
    PRIMARY KEY (provider_id, code, measured_at),
    FOREIGN KEY (provider_id, code) REFERENCES sensors (provider_id, code) ON DELETE CASCADE
) STRICT, WITHOUT ROWID;

CREATE INDEX sensor_readings_measured ON sensor_readings (measured_at);
