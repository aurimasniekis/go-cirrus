package wxstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"sort"
	"time"

	"github.com/aurimasniekis/go-x/sqlitedb"

	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// StoredSensor is a sensor of a provider as stored.
type StoredSensor struct {
	ProviderID string `json:"provider_id"`
	weather.Sensor
	UpdatedAt time.Time `json:"updated_at"`
}

// SensorReading is a stored reading.
type SensorReading struct {
	weather.Reading
	RetrievedAt time.Time `json:"retrieved_at"`
}

// NearSensor is a sensor near a point, with its latest reading (nil when
// none is stored yet).
type NearSensor struct {
	StoredSensor
	DistanceM float64        `json:"distance_m"`
	Latest    *SensorReading `json:"latest,omitempty"`
}

type readingDetails struct {
	States  map[string]weather.State `json:"states,omitempty"`
	Notices []weather.Notice         `json:"notices,omitempty"`
}

// PutSensors replaces a provider's sensors with the list: sensors gone from
// it are removed with their readings.
func (s *Store) PutSensors(ctx context.Context, providerID string, list []weather.Sensor, now time.Time) (int, error) {
	n := 0
	err := s.st.Tx(ctx, "sensors.put", func(tx *sqlitedb.Tx) error {
		for _, x := range list {
			if x.Code == "" || !validPosition(x.Latitude, x.Longitude) {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO sensors (provider_id, code, kind, name, detail, latitude, longitude, updated_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (provider_id, code) DO UPDATE SET kind = excluded.kind, name = excluded.name,
				detail = excluded.detail, latitude = excluded.latitude, longitude = excluded.longitude, updated_at = excluded.updated_at`,
				providerID, x.Code, string(x.Kind), x.Name, x.Detail, x.Latitude, x.Longitude, now.UnixMilli()); err != nil {
				return err
			}
			n++
		}
		if n == 0 {
			return nil // an empty answer never clears what is known
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM sensors WHERE provider_id = ? AND updated_at < ?`, providerID, now.UnixMilli())
		return err
	})
	return n, err
}

func validPosition(lat, lon float64) bool {
	return lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 && (lat != 0 || lon != 0)
}

// Sensors lists a provider's sensors.
func (s *Store) Sensors(ctx context.Context, providerID string) ([]StoredSensor, error) {
	rows, err := s.st.Read().QueryContext(ctx, `SELECT provider_id, code, kind, name, detail, latitude, longitude, updated_at
		FROM sensors WHERE provider_id = ? ORDER BY code`, providerID)
	return store.Collect(rows, err, scanSensor)
}

func scanSensor(r *sql.Rows) (StoredSensor, error) {
	var x StoredSensor
	var kind string
	var updated int64
	err := r.Scan(&x.ProviderID, &x.Code, &kind, &x.Name, &x.Detail, &x.Latitude, &x.Longitude, &updated)
	x.Kind, x.UpdatedAt = weather.SensorKind(kind), timeOf(updated)
	return x, err
}

// PutReadings stores readings of a provider's known sensors; readings of
// sensors it does not know, without a time or without anything measured
// are left out. It returns how many were stored.
func (s *Store) PutReadings(ctx context.Context, providerID string, list []weather.Reading, retrieved time.Time) (int, error) {
	n := 0
	err := s.st.Tx(ctx, "sensor_readings.put", func(tx *sqlitedb.Tx) error {
		for _, r := range list {
			if r.Time.IsZero() || (len(r.Values) == 0 && len(r.States) == 0) {
				continue
			}
			vals, err := json.Marshal(sensorValues(r.Values))
			if err != nil {
				return err
			}
			details, err := json.Marshal(readingDetails{States: r.States, Notices: r.Notices})
			if err != nil {
				return err
			}
			res, err := tx.ExecContext(ctx, `INSERT INTO sensor_readings (provider_id, code, measured_at, vals, details, retrieved_at)
				SELECT ?, ?, ?, ?, ?, ? WHERE EXISTS (SELECT 1 FROM sensors WHERE provider_id = ? AND code = ?)
				ON CONFLICT (provider_id, code, measured_at) DO UPDATE SET vals = excluded.vals, details = excluded.details,
				retrieved_at = excluded.retrieved_at`,
				providerID, r.Sensor, r.Time.UnixMilli(), string(vals), string(details), retrieved.UnixMilli(), providerID, r.Sensor)
			if err != nil {
				return err
			}
			if k, _ := res.RowsAffected(); k > 0 {
				n++
			}
		}
		return nil
	})
	return n, err
}

// sensorValues keeps the known metrics a sensor may report, rounded as
// observations are.
func sensorValues(v weather.Values) weather.Values {
	out := weather.Values{}
	for m, x := range v {
		i, ok := weather.Info(m)
		if !ok || (i.Scope != weather.ScopeSensor && i.Scope != weather.ScopePoint) || math.IsNaN(x) || math.IsInf(x, 0) {
			continue
		}
		out[m] = weather.Round(x, 3)
	}
	return out
}

// Near lists sensors within radius meters of a point, nearest first, each
// with its latest reading, of the given providers (all when empty) and
// kinds (all when empty).
func (s *Store) Near(ctx context.Context, lat, lon, radius float64, providerIDs []string, kinds []weather.SensorKind) ([]NearSensor, error) {
	// A bounding box narrows the scan; the exact distance decides.
	dLat := radius / 111_320
	dLon := radius / (111_320 * math.Max(math.Cos(lat*math.Pi/180), 0.01))
	q := `SELECT provider_id, code, kind, name, detail, latitude, longitude, updated_at FROM sensors
		WHERE latitude BETWEEN ? AND ? AND longitude BETWEEN ? AND ?`
	args := []any{lat - dLat, lat + dLat, lon - dLon, lon + dLon}
	if len(providerIDs) > 0 {
		q += ` AND provider_id IN (` + marks(len(providerIDs)) + `)`
		for _, p := range providerIDs {
			args = append(args, p)
		}
	}
	if len(kinds) > 0 {
		q += ` AND kind IN (` + marks(len(kinds)) + `)`
		for _, k := range kinds {
			args = append(args, string(k))
		}
	}
	rows, err := s.st.Read().QueryContext(ctx, q, args...)
	list, err := store.Collect(rows, err, scanSensor)
	if err != nil {
		return nil, err
	}
	var out []NearSensor
	for _, x := range list {
		d := weather.Distance(lat, lon, x.Latitude, x.Longitude)
		if d > radius {
			continue
		}
		n := NearSensor{StoredSensor: x, DistanceM: math.Round(d)}
		latest, err := s.SensorReadings(ctx, x.ProviderID, x.Code, time.Time{}, time.Time{}, 1)
		if err != nil {
			return nil, err
		}
		if len(latest) > 0 {
			n.Latest = &latest[0]
		}
		out = append(out, n)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].DistanceM < out[j].DistanceM })
	return out, nil
}

// SensorReadings lists a sensor's readings in a period (unbounded ends when
// zero), newest first, at most limit (all when 0).
func (s *Store) SensorReadings(ctx context.Context, providerID, code string, from, to time.Time, limit int) ([]SensorReading, error) {
	q := `SELECT code, measured_at, vals, details, retrieved_at FROM sensor_readings WHERE provider_id = ? AND code = ?`
	args := []any{providerID, code}
	if !from.IsZero() {
		q += ` AND measured_at >= ?`
		args = append(args, from.UnixMilli())
	}
	if !to.IsZero() {
		q += ` AND measured_at <= ?`
		args = append(args, to.UnixMilli())
	}
	q += ` ORDER BY measured_at DESC`
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := s.st.Read().QueryContext(ctx, q, args...)
	return store.Collect(rows, err, func(r *sql.Rows) (SensorReading, error) {
		var x SensorReading
		var at, retrieved int64
		var vals, details string
		if err := r.Scan(&x.Sensor, &at, &vals, &details, &retrieved); err != nil {
			return x, err
		}
		x.Time, x.RetrievedAt = timeOf(at), timeOf(retrieved)
		if err := json.Unmarshal([]byte(vals), &x.Values); err != nil {
			return x, err
		}
		var d readingDetails
		if err := json.Unmarshal([]byte(details), &d); err != nil {
			return x, err
		}
		x.States, x.Notices = d.States, d.Notices
		return x, nil
	})
}
