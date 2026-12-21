package agentapi

import (
	"context"
	"math"
	"time"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/clients"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxview"
)

// NearbyIn asks for the sensors near a location.
type NearbyIn struct {
	Where
	UnitsIn
	RadiusKm float64  `json:"radius_km,omitempty" minimum:"0.5" maximum:"25" doc:"How far to look; default 10"`
	Kinds    []string `json:"kinds,omitempty" enum:"road,river" doc:"road: road weather stations; river: river and lake gauges. Default both"`
	PerKind  int      `json:"per_kind,omitempty" minimum:"1" maximum:"20" doc:"Nearest sensors of each kind; default 5"`
}

// SensorView is a sensor near a location as a client may see it: how far
// and in which direction it is, only as precisely as the client may know
// where the location is.
type SensorView struct {
	Provider string             `json:"provider"`
	Kind     weather.SensorKind `json:"kind" enum:"road,river"`
	Code     string             `json:"code"`
	Name     string             `json:"name"`
	Detail   string             `json:"detail,omitempty" doc:"The road and kilometre, or the river or lake"`
	// Position is given only to clients that see exact coordinates.
	Latitude  *float64 `json:"latitude,omitempty"`
	Longitude *float64 `json:"longitude,omitempty"`
	DistanceM *float64 `json:"distance_m,omitempty" doc:"From the location; rounded up to whole kilometres unless the client sees exact coordinates; absent when coordinates are hidden"`
	Direction string   `json:"direction,omitempty" doc:"From the location: N, NE, E, SE, S, SW, W or NW; absent when coordinates are hidden"`

	Time      *time.Time                 `json:"time,omitempty" doc:"Of the latest reading"`
	Freshness weather.Freshness          `json:"freshness" enum:"fresh,stale,expired,unavailable"`
	Values    map[weather.Metric]float64 `json:"values,omitempty" doc:"Latest reading, in the units of units"`
	Change24h map[weather.Metric]float64 `json:"change_24h,omitempty" doc:"Change since the reading about a day earlier"`
	States    map[string]weather.State   `json:"states,omitempty" doc:"road_surface, precipitation: a code (dry, wet, ice...) and the provider's own words"`
	Notices   []weather.Notice           `json:"notices,omitempty" doc:"Warnings the station itself reports"`
}

// NearbyOut lists sensors near a location.
type NearbyOut struct {
	Location    LocationView              `json:"location"`
	RadiusKm    float64                   `json:"radius_km"`
	Units       map[weather.Metric]string `json:"units"`
	Sensors     []SensorView              `json:"sensors" doc:"Nearest first"`
	Attribution []string                  `json:"attribution"`
	Notes       []string                  `json:"notes,omitempty"`
}

const nearbyNote = "These measure the road or the river near the location, not the weather at the location: " +
	"use get_current_weather for that. Water levels are against each gauge's own zero, not above sea level."

func (a *api) nearbyTools(tag string) {
	tool(a, "get_nearby_readings", "/weather/nearby", "Get road weather stations and river gauges near a location",
		"Road surface temperature and state, friction and visibility on nearby roads; level and temperature of nearby rivers. "+
			"Extra local numbers, not the location's weather.", tag,
		func(ctx context.Context, c clients.Client, in *NearbyIn) (*NearbyOut, error) {
			r, err := a.resolve(ctx, c, in.Where)
			if err != nil {
				return nil, err
			}
			radius := in.RadiusKm
			if radius == 0 {
				radius = 10
			}
			q := wxview.NearbyQuery{RadiusM: min(radius, weather.NearbyRadius/1000) * 1000, PerKind: in.PerKind}
			if q.PerKind == 0 {
				q.PerKind = 5
			}
			for _, k := range in.Kinds {
				q.Kinds = append(q.Kinds, weather.SensorKind(k))
			}
			near, err := a.View.Nearby(ctx, r.loc, q, in.prefs(ctx, a.Deps))
			if err != nil {
				return nil, err
			}
			level := precision(c, r.loc)
			out := &NearbyOut{
				Location: locationView(c, r.loc, a.defaultSlug(ctx)), RadiusKm: q.RadiusM / 1000, Units: near.Units,
				Sensors: make([]SensorView, 0, len(near.Sensors)), Attribution: append([]string{}, attributions(near.Sources)...),
				Notes: append(r.notes, nearbyNote),
			}
			for _, s := range near.Sensors {
				out.Sensors = append(out.Sensors, sensorView(s, level))
			}
			switch {
			case r.loc.Kind == catalog.KindTemporary:
				out.Notes = append(out.Notes, "Nearby readings are collected for saved locations only.")
			case len(near.Sources) == 0:
				out.Notes = append(out.Notes, "No source of nearby readings is set up for this location.")
			case len(out.Sensors) == 0:
				out.Notes = append(out.Notes, "No sensor within the radius.")
			}
			return out, nil
		})
}

// precision is how precisely a client may know where a location is: the
// coarser of the client's level and the location's own privacy.
func precision(c clients.Client, l catalog.Location) string {
	switch {
	case l.Privacy == catalog.PrivacyPrivate || c.Coordinates == clients.CoordinatesHidden:
		return clients.CoordinatesHidden
	case l.Privacy == catalog.PrivacyApproximate || c.Coordinates == clients.CoordinatesApproximate:
		return clients.CoordinatesApproximate
	}
	return clients.CoordinatesExact
}

// sensorView gives where a sensor is only as precisely as the level allows.
// A sensor's own position is public, so with an exact distance and direction
// it would give away the location's: approximate clients get the distance
// rounded up to whole kilometres and no position, hidden ones neither.
func sensorView(s wxview.NearbySensor, level string) SensorView {
	v := SensorView{Provider: s.Provider, Kind: s.Kind, Code: s.Code, Name: s.Name, Detail: s.Detail,
		Time: s.Time, Freshness: s.Freshness, Values: s.Values, Change24h: s.Change24h, States: s.States, Notices: s.Notices}
	switch level {
	case clients.CoordinatesExact:
		lat, lon, d := s.Latitude, s.Longitude, s.DistanceM
		v.Latitude, v.Longitude, v.DistanceM, v.Direction = &lat, &lon, &d, s.Direction
	case clients.CoordinatesApproximate:
		d := math.Max(1, math.Ceil(s.DistanceM/1000)) * 1000
		v.DistanceM, v.Direction = &d, s.Direction
	}
	return v
}
