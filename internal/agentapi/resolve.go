package agentapi

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/aurimasniekis/go-x/apperr"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/clients"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/settings"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxview"
)

// Where names the location a tool answers about.
type Where struct {
	Location  string   `json:"location,omitempty" doc:"Location slug or alias, from list_locations. Default: the default location"`
	Latitude  *float64 `json:"latitude,omitempty" minimum:"-90" maximum:"90" doc:"Instead of location: a point (needs permission for arbitrary locations)"`
	Longitude *float64 `json:"longitude,omitempty" minimum:"-180" maximum:"180"`
	Timezone  string   `json:"timezone,omitempty" doc:"IANA zone of the point, if known (from search_locations)"`
}

// UnitsIn chooses the units of an answer.
type UnitsIn struct {
	Units string `json:"units,omitempty" enum:"metric,imperial,canonical" doc:"metric: °C, m/s, mm, hPa, km; imperial: °F, mph, in; canonical: SI as stored. Default: the configured units"`
}

func (u UnitsIn) prefs(ctx context.Context, d Deps) weather.UnitPrefs {
	if p, ok := weather.Preset(u.Units); ok {
		return p
	}
	return d.View.Units(ctx)
}

// LocationView is a location as a client sees it.
type LocationView struct {
	Slug      string   `json:"slug" doc:"Name it by this in other tools"`
	Name      string   `json:"name"`
	Timezone  string   `json:"timezone"`
	Country   string   `json:"country,omitempty"`
	Latitude  *float64 `json:"latitude,omitempty" doc:"Absent or rounded as the client's permission and the location's privacy say"`
	Longitude *float64 `json:"longitude,omitempty"`
	Elevation *float64 `json:"elevation,omitempty"`
	Kind      string   `json:"kind" enum:"saved,temporary"`
	Tags      []string `json:"tags,omitempty"`
	Default   bool     `json:"default,omitempty" doc:"Used when a tool names no location"`
}

func locationView(c clients.Client, l catalog.Location, def string) LocationView {
	lat, lon := c.Disclose(l)
	v := LocationView{Slug: l.Slug, Name: l.Name, Timezone: l.Timezone, Country: l.Country, Latitude: lat, Longitude: lon, Kind: l.Kind,
		Tags: l.Tags, Default: def != "" && def == l.Slug}
	if lat != nil {
		v.Elevation = l.Elevation
	}
	return v
}

// resolved is a location an answer is about.
type resolved struct {
	loc   catalog.Location
	notes []string
}

// resolve finds the location of a request: a granted location by slug, a
// point (when the client may ask about arbitrary locations; collected on
// demand), or the default location.
func (a *api) resolve(ctx context.Context, c clients.Client, w Where) (resolved, error) {
	switch {
	case w.Location != "":
		l, err := a.Clients.Location(ctx, c, w.Location)
		return resolved{loc: l}, err
	case w.Latitude != nil || w.Longitude != nil:
		if w.Latitude == nil || w.Longitude == nil {
			return resolved{}, apperr.New(apperr.CodeInvalid, "give both latitude and longitude")
		}
		if !c.ArbitraryLocations {
			return resolved{}, apperr.New(apperr.CodeForbidden, "this client may only ask about its locations (list_locations)")
		}
		return a.point(ctx, *w.Latitude, *w.Longitude, "", w.Timezone)
	}
	g, err := settings.Get[settings.General](ctx, a.Store.Read())
	if err != nil {
		return resolved{}, err
	}
	if g.DefaultLocation != "" {
		if l, err := a.Clients.Location(ctx, c, g.DefaultLocation); err == nil {
			return resolved{loc: l}, nil
		}
	}
	locs, err := a.Clients.Locations(ctx, c)
	if err != nil {
		return resolved{}, err
	}
	if len(locs) == 1 {
		return resolved{loc: locs[0]}, nil
	}
	return resolved{}, apperr.New(apperr.CodeInvalid, "name a location (list_locations shows the %d available)", len(locs))
}

// point returns the temporary location of a point, collecting its data
// first when there is none yet.
func (a *api) point(ctx context.Context, lat, lon float64, name, zone string) (resolved, error) {
	l, err := a.Catalog.Temporary(ctx, lat, lon, name, zone)
	if err != nil {
		return resolved{}, err
	}
	r := resolved{loc: l, notes: []string{"Not a saved location: coordinates were rounded to about 1 km and data was collected on demand."}}
	if a.Collector != nil {
		wait := a.Wait
		if wait == 0 {
			wait = 20 * time.Second
		}
		pending, err := a.Collector.Ensure(ctx, l.ID, wait)
		if err != nil {
			return r, err
		}
		if pending > 0 {
			r.notes = append(r.notes, fmt.Sprintf("%d sources had not answered yet; ask again shortly for a fuller answer.", pending))
		}
	}
	return r, nil
}

// historyFrom checks a local date against the client's history limit.
func historyFrom(c clients.Client, l catalog.Location, date string, now time.Time) error {
	if c.HistoryDays <= 0 {
		return apperr.New(apperr.CodeForbidden, "this client may not read history")
	}
	earliest := weather.LocalDate(now.AddDate(0, 0, -c.HistoryDays), l.Zone())
	if date < earliest {
		return apperr.New(apperr.CodeForbidden, "this client may read history back to %s (%d days)", earliest, c.HistoryDays)
	}
	return nil
}

// metricsOf parses metric names of a scope.
func metricsOf(names []string, scopes ...weather.Scope) ([]weather.Metric, error) {
	var out []weather.Metric
	var bad []string
	for _, n := range names {
		m := weather.Metric(strings.TrimSpace(n))
		ok := false
		for _, s := range scopes {
			ok = ok || weather.Known(m, s)
		}
		if !ok {
			bad = append(bad, n)
			continue
		}
		out = append(out, m)
	}
	if len(bad) > 0 {
		return nil, apperr.New(apperr.CodeInvalid, "unknown metrics: %s (list_providers lists them)", strings.Join(bad, ", "))
	}
	return out, nil
}

// attributions lists the attribution of each source used.
func attributions(srcs ...[]wxview.Source) []string {
	var out []string
	for _, list := range srcs {
		for _, s := range list {
			if s.Used && s.Attribution != "" && !slices.Contains(out, s.Attribution) {
				out = append(out, s.Attribution)
			}
		}
	}
	return out
}

// parseTime reads an RFC 3339 time or a local date (its start).
func parseTime(s string, loc *time.Location) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	if t, err := time.ParseInLocation(weather.DateLayout, s, loc); err == nil {
		return t, nil
	}
	if t, err := time.ParseInLocation("2006-01-02T15:04", s, loc); err == nil {
		return t, nil
	}
	return time.Time{}, apperr.New(apperr.CodeInvalid, "%q is not a time: use 2026-06-20T08:00:00+03:00 or 2026-06-20", s)
}

// unsupported lists usable providers that cannot answer a capability for a
// location, so a missing comparison series is explained.
func unsupported(provs []catalog.Provider, l catalog.Location, cap provider.Capability) []string {
	var out []string
	for _, p := range provs {
		if !p.Usable || p.Info.Has(cap) && p.Info.CoversPoint(l.Latitude, l.Longitude, l.Country) {
			continue
		}
		if p.Info.Has(provider.HourlyForecast) || p.Info.Has(provider.CurrentObservation) || p.Info.Has(provider.CurrentModeled) {
			out = append(out, p.Slug)
		}
	}
	return out
}
