package meteolt

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// The hydrological stations of Meteo.lt (about 95 river and lake gauges)
// report hourly water level and water temperature, the last 30 days of
// them. Cirrus shows them as readings near locations: a gauge measures its
// river, not a location's weather. A water level is in centimetres against
// the zero of the station's gauge, not above sea level, so levels of two
// stations do not compare; the change at one station does.

type hydroStation struct {
	Code        string      `json:"code"`
	Name        string      `json:"name"`
	WaterBody   string      `json:"waterBody"`
	Coordinates coordinates `json:"coordinates"`
}

// Sensors implements provider.SensorLister: the hydrological stations.
func (c *Client) Sensors(ctx context.Context) ([]weather.Sensor, error) {
	var list []hydroStation
	if err := c.get(ctx, "/hydro-stations", false, &list); err != nil {
		return nil, err
	}
	out := make([]weather.Sensor, 0, len(list))
	for _, s := range list {
		if s.Code == "" {
			continue
		}
		out = append(out, weather.Sensor{Code: s.Code, Kind: weather.RiverSensor, Name: s.Name, Detail: strings.TrimSpace(s.WaterBody),
			Latitude: s.Coordinates.Latitude, Longitude: s.Coordinates.Longitude})
	}
	return out, nil
}

type hydroObservations struct {
	Station      hydroStation `json:"station"`
	Observations []struct {
		Time             string   `json:"observationTimeUtc"`
		WaterLevel       *float64 `json:"waterLevel"`
		WaterTemperature *float64 `json:"waterTemperature"`
	} `json:"observations"`
}

// Readings implements provider.ReadingReader: the last 24 hours of each
// station of the list. A station without data is left out; the call fails
// only when every station does.
func (c *Client) Readings(ctx context.Context, sensors []weather.Sensor) ([]weather.Reading, error) {
	var out []weather.Reading
	var last error
	ok := 0
	for _, s := range sensors {
		if s.Kind != weather.RiverSensor {
			continue
		}
		var res hydroObservations
		err := c.get(ctx, "/hydro-stations/"+url.PathEscape(s.Code)+"/observations/measured/latest", true, &res)
		if err != nil {
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			if !errors.Is(err, fetch.ErrNotFound) {
				last = err
			}
			continue
		}
		ok++
		for _, o := range res.Observations {
			t, err := time.ParseInLocation(timeLayout, o.Time, time.UTC)
			if err != nil {
				continue
			}
			v := weather.Values{}
			v.Set(weather.WaterLevel, o.WaterLevel)
			// Under ice the water temperature is not measured: unknown.
			v.Set(weather.WaterTemperature, o.WaterTemperature)
			if len(v) > 0 {
				out = append(out, weather.Reading{Sensor: s.Code, Time: t, Values: v})
			}
		}
	}
	if ok == 0 && last != nil {
		return nil, last
	}
	return out, nil
}
