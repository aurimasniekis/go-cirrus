package weather

import "time"

// SensorKind is what a sensor near a location measures.
type SensorKind string

// NearbyRadius is how far from a location, in meters, Cirrus collects
// and shows the readings of sensors.
const NearbyRadius = 25_000.0

// Sensor kinds.
const (
	// RoadSensor is a road weather station: road surface, air, wind,
	// visibility.
	RoadSensor SensorKind = "road"
	// RiverSensor is a river or lake gauge: water level and temperature.
	RiverSensor SensorKind = "river"
)

// SensorKinds lists every sensor kind.
func SensorKinds() []SensorKind { return []SensorKind{RoadSensor, RiverSensor} }

// Sensor is a provider's sensor whose readings Cirrus shows near
// locations. Its readings are extra local numbers (the road's surface, the
// river's level), never a location's own conditions: a road station stands
// by the road and a gauge by the water, not where the location is.
type Sensor struct {
	Code string     `json:"code"`
	Kind SensorKind `json:"kind" enum:"road,river"`
	Name string     `json:"name"`
	// Detail places the sensor: the road and kilometre, or the river.
	Detail    string  `json:"detail,omitempty"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// Reading is what a sensor measured at a time.
type Reading struct {
	Sensor string    `json:"sensor"`
	Time   time.Time `json:"time"`
	// Values are in canonical units; a missing key is unknown.
	Values Values `json:"values"`
	// States are conditions a sensor reports as categories, by name
	// (road_surface: wet; precipitation: drizzle).
	States map[string]State `json:"states,omitempty"`
	// Notices are the provider's own remarks on the conditions.
	Notices []Notice `json:"notices,omitempty"`
}

// State is a reported category: Code is Cirrus's (wet), Text the
// provider's own words, kept when Cirrus has no code for them.
type State struct {
	Code string `json:"code,omitempty" doc:"Cirrus's code; empty when the provider's text is not one Cirrus knows"`
	Text string `json:"text" doc:"The provider's own text (untrusted; in the provider's language)"`
}

// Notice is a provider's remark on a reading, such as a slippery-road
// warning of a road weather station.
type Notice struct {
	Code string `json:"code,omitempty" doc:"The provider's code"`
	Text string `json:"text" doc:"English when Cirrus knows the code, else the provider's own text (untrusted)"`
}

// States of road surfaces.
const (
	SurfaceDry   = "dry"
	SurfaceDamp  = "damp"
	SurfaceWet   = "wet"
	SurfaceSlush = "slush"
	SurfaceSnow  = "snow"
	SurfaceIce   = "ice"
	SurfaceFrost = "frost"
)
