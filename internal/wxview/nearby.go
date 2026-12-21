package wxview

import (
	"context"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/aurimasniekis/go-x/apperr"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// Nearby is what sensors near a location read: road weather stations and
// river gauges. Their numbers are extra local readings (the road's surface,
// the river's level), never the location's own conditions.
type Nearby struct {
	Location LocationRef `json:"location"`
	RadiusM  float64     `json:"radius_m"`
	// Units are the unit symbols of the values, by metric.
	Units   map[weather.Metric]string `json:"units"`
	Sensors []NearbySensor            `json:"sensors"`
	// Sources are the providers asked, with their attribution.
	Sources []Source `json:"sources"`
}

// NearbySensor is one sensor near a location and its latest reading.
type NearbySensor struct {
	Provider     string             `json:"provider" doc:"Provider slug"`
	ProviderName string             `json:"provider_name"`
	Kind         weather.SensorKind `json:"kind" enum:"road,river"`
	Code         string             `json:"code"`
	Name         string             `json:"name"`
	Detail       string             `json:"detail,omitempty" doc:"The road and kilometre, or the river or lake"`
	Latitude     float64            `json:"latitude"`
	Longitude    float64            `json:"longitude"`
	DistanceM    float64            `json:"distance_m" doc:"From the location"`
	Direction    string             `json:"direction" doc:"Compass direction from the location: N, NE, E, SE, S, SW, W or NW"`
	// Time is the latest reading's; nil when none was collected yet.
	Time      *time.Time        `json:"time,omitempty"`
	Freshness weather.Freshness `json:"freshness" enum:"fresh,stale,expired,unavailable"`
	// Values are the latest reading's, in the units of Units.
	Values map[weather.Metric]float64 `json:"values,omitempty"`
	// Change24h is how much each value changed since the reading about a
	// day earlier (a river rising 12 cm), when there is one.
	Change24h map[weather.Metric]float64 `json:"change_24h,omitempty"`
	States    map[string]weather.State   `json:"states,omitempty"`
	Notices   []weather.Notice           `json:"notices,omitempty"`
}

// NearbyQuery selects the sensors of an answer.
type NearbyQuery struct {
	// RadiusM bounds the distance (at most weather.NearbyRadius).
	RadiusM float64
	// Kinds limits the kinds of sensor; empty: all.
	Kinds []weather.SensorKind
	// PerKind caps the sensors of each kind, nearest first; 0: no cap.
	PerKind int
}

// Nearby answers what sensors near a location read.
func (s *Service) Nearby(ctx context.Context, l catalog.Location, q NearbyQuery, units weather.UnitPrefs) (Nearby, error) {
	radius := q.RadiusM
	if radius <= 0 || radius > weather.NearbyRadius {
		radius = weather.NearbyRadius
	}
	out := Nearby{Location: refOf(l), RadiusM: radius, Units: map[weather.Metric]string{}, Sensors: []NearbySensor{}, Sources: []Source{}}
	provs, err := s.providers(ctx)
	if err != nil {
		return out, err
	}
	byID := map[string]catalog.Provider{}
	var ids []string
	for _, p := range provs {
		if l.Collects(p, provider.NearbyReadings) {
			byID[p.ID] = p
			ids = append(ids, p.ID)
		}
	}
	if len(ids) == 0 {
		return out, nil
	}
	near, err := s.wx.Near(ctx, l.Latitude, l.Longitude, radius, ids, q.Kinds)
	if err != nil {
		return out, err
	}
	now := s.now()
	count := map[weather.SensorKind]int{}
	used := map[string]bool{}
	for _, n := range near {
		if q.PerKind > 0 && count[n.Kind] >= q.PerKind {
			continue
		}
		count[n.Kind]++
		p := byID[n.ProviderID]
		x := NearbySensor{Provider: p.Slug, ProviderName: p.Name, Kind: n.Kind, Code: n.Code, Name: n.Name, Detail: n.Detail,
			Latitude: n.Latitude, Longitude: n.Longitude, DistanceM: n.DistanceM, Direction: compass(l.Latitude, l.Longitude, n.Latitude, n.Longitude),
			Freshness: weather.Unavailable}
		if r := n.Latest; r != nil {
			t := r.Time
			x.Time, x.Freshness = &t, freshness(p, provider.NearbyReadings, r.Time, now)
			x.Values, x.States, x.Notices = units.Convert(r.Values), r.States, r.Notices
			for m := range r.Values {
				if i, ok := weather.Info(m); ok {
					out.Units[m] = weather.Symbol(units.For(i.Quantity))
				}
			}
			x.Change24h, err = s.change24h(ctx, n.ProviderID, n.Code, r.Time, r.Values, units)
			if err != nil {
				return out, err
			}
			used[p.ID] = true
		}
		out.Sensors = append(out.Sensors, x)
	}
	// Road stations first, then rivers; nearest first within each.
	kindOrder := func(k weather.SensorKind) int { return slices.Index(weather.SensorKinds(), k) }
	sort.SliceStable(out.Sensors, func(i, j int) bool {
		return kindOrder(out.Sensors[i].Kind) < kindOrder(out.Sensors[j].Kind)
	})
	for _, id := range ids {
		src := sourceOf(byID[id])
		src.Used = used[id]
		if src.Used {
			src.Freshness = weather.Fresh
			for _, x := range out.Sensors {
				if x.Provider == src.Provider && x.Freshness != weather.Unavailable && worse(x.Freshness, src.Freshness) {
					src.Freshness = x.Freshness
				}
			}
		}
		out.Sources = append(out.Sources, src)
	}
	return out, nil
}

// worse reports whether freshness a is worse than b.
func worse(a, b weather.Freshness) bool {
	rank := map[weather.Freshness]int{weather.Fresh: 0, weather.Stale: 1, weather.Expired: 2, weather.Unavailable: 3}
	return rank[a] > rank[b]
}

// change24h compares a reading with the one closest to a day before it,
// within two hours either way; metrics without both values are left out.
func (s *Service) change24h(ctx context.Context, providerID, code string, at time.Time, now weather.Values,
	units weather.UnitPrefs) (map[weather.Metric]float64, error) {
	day := at.Add(-24 * time.Hour)
	list, err := s.wx.SensorReadings(ctx, providerID, code, day.Add(-2*time.Hour), day.Add(2*time.Hour), 0)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	best := list[0]
	for _, r := range list[1:] {
		if r.Time.Sub(day).Abs() < best.Time.Sub(day).Abs() {
			best = r
		}
	}
	out := map[weather.Metric]float64{}
	for m, x := range now {
		y, ok := best.Values[m]
		i, known := weather.Info(m)
		if !ok || !known || i.Kind == weather.Angle {
			continue
		}
		u := units.For(i.Quantity)
		out[m] = weather.Round(weather.ConvertDelta(i.Quantity, u, x-y), weather.Decimals(i.Quantity, u))
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// compass is the direction of a point from another, as one of eight
// compass points.
func compass(lat1, lon1, lat2, lon2 float64) string {
	rad := math.Pi / 180
	y := math.Sin((lon2-lon1)*rad) * math.Cos(lat2*rad)
	x := math.Cos(lat1*rad)*math.Sin(lat2*rad) - math.Sin(lat1*rad)*math.Cos(lat2*rad)*math.Cos((lon2-lon1)*rad)
	deg := math.Mod(math.Atan2(y, x)/rad+360, 360)
	return []string{"N", "NE", "E", "SE", "S", "SW", "W", "NW"}[int(math.Round(deg/45))%8]
}

// SensorHistory is a nearby sensor's readings over a period.
type SensorHistory struct {
	Location LocationRef               `json:"location"`
	Sensor   NearbySensor              `json:"sensor" doc:"The sensor and its latest reading"`
	Units    map[weather.Metric]string `json:"units"`
	Readings []SensorPoint             `json:"readings" doc:"Oldest first"`
	Source   Source                    `json:"source"`
}

// SensorPoint is one reading of a history, in the units of the answer.
type SensorPoint struct {
	Time   time.Time                  `json:"time"`
	Values map[weather.Metric]float64 `json:"values"`
	States map[string]weather.State   `json:"states,omitempty"`
}

// SensorHistory answers the readings of a sensor near a location (within
// weather.NearbyRadius) from a provider the location collects them from.
func (s *Service) SensorHistory(ctx context.Context, l catalog.Location, providerSlug, code string, from, to time.Time,
	units weather.UnitPrefs) (SensorHistory, error) {
	out := SensorHistory{Location: refOf(l), Units: map[weather.Metric]string{}, Readings: []SensorPoint{}}
	near, err := s.Nearby(ctx, l, NearbyQuery{}, units)
	if err != nil {
		return out, err
	}
	i := slices.IndexFunc(near.Sensors, func(x NearbySensor) bool { return x.Provider == providerSlug && x.Code == code })
	if i < 0 {
		return out, apperr.New(apperr.CodeNotFound, "no sensor %s of %s near %s", code, providerSlug, l.Name)
	}
	out.Sensor = near.Sensors[i]
	for _, src := range near.Sources {
		if src.Provider == providerSlug {
			out.Source = src
		}
	}
	p, err := s.cat.Provider(ctx, providerSlug)
	if err != nil {
		return out, err
	}
	list, err := s.wx.SensorReadings(ctx, p.ID, code, from, to, 0)
	if err != nil {
		return out, err
	}
	for j := len(list) - 1; j >= 0; j-- {
		r := list[j]
		for m := range r.Values {
			if i, ok := weather.Info(m); ok {
				out.Units[m] = weather.Symbol(units.For(i.Quantity))
			}
		}
		out.Readings = append(out.Readings, SensorPoint{Time: r.Time, Values: units.Convert(r.Values), States: r.States})
	}
	return out, nil
}
