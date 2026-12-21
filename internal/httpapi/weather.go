package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/humakit"

	"github.com/aurimasniekis/go-cirrus/internal/alerts"
	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/collector"
	"github.com/aurimasniekis/go-cirrus/internal/identity"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/rules"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/wxstore"
	"github.com/aurimasniekis/go-cirrus/internal/wxview"
)

// Weather is what the weather operations need.
type Weather struct {
	Store     *store.Store
	Catalog   *catalog.Catalog
	Collector *collector.Collector
	View      *wxview.Service
	Wx        *wxstore.Store
	Alerts    *alerts.Service
	Rules     *rules.Service
}

// AdapterInfo describes a provider type that instances can be made of.
type AdapterInfo struct {
	provider.Info
	Collected []provider.CapabilitySpec `json:"collected" doc:"Capabilities Cirrus collects from it, with their freshness"`
}

// SiteList lists a provider's stations or places.
type SiteList = List[catalog.Site]

// ProviderCheck is the outcome of checking a provider's configuration.
type ProviderCheck struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

// AddWeather declares providers, locations, weather, collection, warnings
// and rules.
func AddWeather(ops *Operations, w Weather) {
	w.addProviders(ops)
	w.addLocations(ops)
	w.addReads(ops)
	w.addCollection(ops)
	w.addAlerts(ops)
	w.addRules(ops)
}

func (w Weather) addProviders(ops *Operations) {
	read, manage, tags := Can(identity.WeatherRead), Can(identity.ProvidersManage), []string{"Providers"}
	Add(ops, huma.Operation{OperationID: "list-provider-types", Method: http.MethodGet, Path: "/provider-types", Summary: "List the kinds of provider Cirrus supports", Tags: tags}, read,
		func(context.Context, *struct{}) (*List[AdapterInfo], error) {
			var out []AdapterInfo
			for _, info := range w.Catalog.Registry().Infos() {
				out = append(out, AdapterInfo{Info: info, Collected: info.Capabilities})
			}
			return listOf(out), nil
		})
	Add(ops, huma.Operation{OperationID: "list-providers", Method: http.MethodGet, Path: "/providers", Summary: "List providers", Tags: tags}, read,
		func(ctx context.Context, _ *struct{}) (*List[catalog.Provider], error) {
			items, err := w.Catalog.Providers(ctx)
			return listOf(items), err
		})
	Add(ops, huma.Operation{OperationID: "get-provider", Method: http.MethodGet, Path: "/providers/{id}", Summary: "Get a provider", Tags: tags}, read,
		func(ctx context.Context, in *ByID) (*Versioned[catalog.Provider], error) {
			return versioned(w.Catalog.Provider(ctx, in.ID))
		})
	Add(ops, huma.Operation{OperationID: "create-provider", Method: http.MethodPost, Path: "/providers", Summary: "Add a provider",
		Description: "API keys are encrypted and never returned. Providers whose terms need acceptance stay unusable until accept_terms is sent by a person.",
		Tags:        tags, DefaultStatus: http.StatusCreated}, manage,
		func(ctx context.Context, in *struct{ Body catalog.ProviderInput }) (*Versioned[catalog.Provider], error) {
			return versioned(w.Catalog.CreateProvider(ctx, in.Body))
		})
	Add(ops, huma.Operation{OperationID: "update-provider", Method: http.MethodPut, Path: "/providers/{id}", Summary: "Change a provider", Tags: tags}, manage,
		func(ctx context.Context, in *struct {
			ByID
			humakit.IfMatchInput
			Body catalog.ProviderInput
		}) (*Versioned[catalog.Provider], error) {
			return versioned(w.Catalog.UpdateProvider(ctx, in.ID, in.Body, matches[catalog.Provider](in.IfMatchInput)))
		})
	Add(ops, huma.Operation{OperationID: "delete-provider", Method: http.MethodDelete, Path: "/providers/{id}", Summary: "Remove a provider",
		Description: "Collected data stays in the history, labelled with the provider's slug.", Tags: tags}, manage,
		func(ctx context.Context, in *ByID) (*struct{}, error) {
			return nil, w.Catalog.DeleteProvider(ctx, in.ID)
		})
	Add(ops, huma.Operation{OperationID: "check-provider", Method: http.MethodPost, Path: "/providers/{id}/check", Summary: "Make one request to check a provider", Tags: tags}, manage,
		func(ctx context.Context, in *ByID) (*struct{ Body ProviderCheck }, error) {
			p, err := w.Catalog.Provider(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			out := &struct{ Body ProviderCheck }{}
			cl, err := w.Catalog.Client(ctx, p)
			if err == nil {
				err = cl.Check(ctx)
			}
			out.Body.OK = err == nil
			if err != nil {
				// Errors of the fetch layer never carry credentials.
				out.Body.Message = err.Error()
			}
			return out, nil
		})
	Add(ops, huma.Operation{OperationID: "list-provider-sites", Method: http.MethodGet, Path: "/providers/{id}/sites", Summary: "List a provider's stations or places", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			ByID
			Kind      string  `query:"kind" enum:"station,place" default:"station"`
			Latitude  float64 `query:"latitude"`
			Longitude float64 `query:"longitude"`
			Near      bool    `query:"near" doc:"Sort by distance from latitude, longitude"`
			Limit     int     `query:"limit" minimum:"1" maximum:"5000" default:"100"`
		}) (*SiteList, error) {
			p, err := w.Catalog.Provider(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			var near *[2]float64
			if in.Near {
				near = &[2]float64{in.Latitude, in.Longitude}
			}
			kind := in.Kind
			if kind == "" {
				kind = "station"
			}
			items, err := w.Catalog.Sites(ctx, p.ID, kind, near, max(in.Limit, 1))
			return listOf(items), err
		})
	Add(ops, huma.Operation{OperationID: "refresh-provider-sites", Method: http.MethodPost, Path: "/providers/{id}/sites/refresh", Summary: "Fetch a provider's stations and places again", Tags: tags}, manage,
		func(ctx context.Context, in *ByID) (*struct {
			Body struct {
				Sites int `json:"sites"`
			}
		}, error) {
			p, err := w.Catalog.Provider(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			n, err := w.Catalog.RefreshSites(ctx, p)
			out := &struct {
				Body struct {
					Sites int `json:"sites"`
				}
			}{}
			out.Body.Sites = n
			return out, err
		})
}

// PlaceResult is a geocoded place.
type PlaceResult struct {
	weather.Place
	Provider string `json:"provider"`
}

func (w Weather) addLocations(ops *Operations) {
	read, manage, tags := Can(identity.WeatherRead), Can(identity.LocationsManage), []string{"Locations"}
	Add(ops, huma.Operation{OperationID: "list-locations", Method: http.MethodGet, Path: "/locations", Summary: "List locations", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			Kind    string `query:"kind" enum:"saved,temporary,all" default:"saved"`
			Removed bool   `query:"removed" doc:"Include removed locations (their history is kept)"`
		}) (*List[catalog.Location], error) {
			kind := in.Kind
			switch kind {
			case "", "saved":
				kind = catalog.KindSaved
			case "all":
				kind = ""
			}
			items, err := w.Catalog.Locations(ctx, catalog.LocationFilter{Kind: kind, IncludeRemoved: in.Removed})
			return listOf(items), err
		})
	Add(ops, huma.Operation{OperationID: "get-location", Method: http.MethodGet, Path: "/locations/{id}", Summary: "Get a location by ID, slug or alias", Tags: tags}, read,
		func(ctx context.Context, in *ByID) (*Versioned[catalog.Location], error) {
			return versioned(w.Catalog.Location(ctx, in.ID))
		})
	Add(ops, huma.Operation{OperationID: "create-location", Method: http.MethodPost, Path: "/locations", Summary: "Add a location",
		Description: "Adding a location whose slug belonged to a removed one revives it with its history.", Tags: tags, DefaultStatus: http.StatusCreated}, manage,
		func(ctx context.Context, in *struct{ Body catalog.LocationInput }) (*Versioned[catalog.Location], error) {
			l, err := w.Catalog.CreateLocation(ctx, in.Body)
			if err == nil {
				w.Collector.Wake()
			}
			return versioned(l, err)
		})
	Add(ops, huma.Operation{OperationID: "update-location", Method: http.MethodPut, Path: "/locations/{id}", Summary: "Change a location",
		Description: "A new slug keeps the old one as an alias. Moving more than 50 m chooses stations and places again.", Tags: tags}, manage,
		func(ctx context.Context, in *struct {
			ByID
			humakit.IfMatchInput
			Body catalog.LocationInput
		}) (*Versioned[catalog.Location], error) {
			l, err := w.Catalog.UpdateLocation(ctx, in.ID, in.Body, matches[catalog.Location](in.IfMatchInput))
			if err == nil {
				w.Collector.Wake()
			}
			return versioned(l, err)
		})
	Add(ops, huma.Operation{OperationID: "remove-location", Method: http.MethodDelete, Path: "/locations/{id}", Summary: "Remove a location",
		Description: "Stops collecting and hides the location; its history is kept. With purge, a removed location's history is deleted for good.",
		Tags:        tags}, manage,
		func(ctx context.Context, in *struct {
			ByID
			Purge bool `query:"purge" doc:"Delete the history of an already removed location"`
		}) (*struct{}, error) {
			if in.Purge {
				return nil, w.Catalog.PurgeLocation(ctx, in.ID)
			}
			return nil, w.Catalog.RemoveLocation(ctx, in.ID)
		})
	Add(ops, huma.Operation{OperationID: "bind-location", Method: http.MethodPost, Path: "/locations/{id}/bindings", Summary: "Choose a provider's station, place or warning area",
		Description: "An empty code returns to the automatic (nearest) choice.", Tags: tags}, manage,
		func(ctx context.Context, in *struct {
			ByID
			Body catalog.BindInput
		}) (*Versioned[catalog.Location], error) {
			l, err := w.Catalog.Bind(ctx, in.ID, in.Body)
			if err == nil {
				w.Collector.Wake()
			}
			return versioned(l, err)
		})
	Add(ops, huma.Operation{OperationID: "search-places", Method: http.MethodGet, Path: "/places", Summary: "Find places by name, to add as locations", Tags: tags}, manage,
		func(ctx context.Context, in *struct {
			Query string `query:"q" minLength:"2" maxLength:"100" required:"true"`
			Limit int    `query:"limit" minimum:"1" maximum:"20" default:"8"`
		}) (*List[PlaceResult], error) {
			provs, err := w.Catalog.Providers(ctx)
			if err != nil {
				return nil, err
			}
			for _, p := range provs {
				if !p.Usable || !provider.Enabled(p.Info, p.Config, provider.LocationSearch) {
					continue
				}
				cl, err := w.Catalog.Client(ctx, p)
				if err != nil {
					continue
				}
				if s, ok := cl.(provider.PlaceSearcher); ok {
					places, err := s.Search(ctx, in.Query, max(in.Limit, 1))
					if err != nil {
						return nil, err
					}
					out := make([]PlaceResult, len(places))
					for i, pl := range places {
						out[i] = PlaceResult{Place: pl, Provider: p.Slug}
					}
					return listOf(out), nil
				}
			}
			return nil, apperr.New(apperr.CodeUnavailable, "no provider that can search places is configured")
		})
}

type LocQuery struct {
	ID    string `path:"id" doc:"Location ID, slug or alias"`
	Units string `query:"units" enum:"metric,imperial,canonical" doc:"Default: the configured units"`
}

func (q LocQuery) units(ctx context.Context, w Weather) weather.UnitPrefs {
	if p, ok := weather.Preset(q.Units); ok {
		return p
	}
	return w.View.Units(ctx)
}

func parseMetrics(names []string, scopes ...weather.Scope) ([]weather.Metric, error) {
	var out []weather.Metric
	for _, n := range names {
		m := weather.Metric(n)
		ok := false
		for _, s := range scopes {
			ok = ok || weather.Known(m, s)
		}
		if !ok {
			return nil, apperr.New(apperr.CodeInvalid, "unknown metric %q", n)
		}
		out = append(out, m)
	}
	return out, nil
}

func (w Weather) addReads(ops *Operations) {
	read, tags := Can(identity.WeatherRead), []string{"Weather"}
	loc := func(ctx context.Context, ref string) (catalog.Location, error) { return w.Catalog.Location(ctx, ref) }
	Add(ops, huma.Operation{OperationID: "get-current", Method: http.MethodGet, Path: "/locations/{id}/current", Summary: "Current conditions", Tags: tags}, read,
		func(ctx context.Context, in *LocQuery) (*struct{ Body wxview.Current }, error) {
			l, err := loc(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			cur, err := w.View.CurrentIn(ctx, l, in.units(ctx, w))
			return &struct{ Body wxview.Current }{cur}, err
		})
	Add(ops, huma.Operation{OperationID: "get-forecast", Method: http.MethodGet, Path: "/locations/{id}/forecast", Summary: "Forecast of one provider", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			LocQuery
			Provider string   `query:"provider"`
			Hours    int      `query:"hours" minimum:"1" maximum:"384" default:"48"`
			Days     int      `query:"days" minimum:"1" maximum:"16" default:"10"`
			Metrics  []string `query:"metrics" explode:"false"`
		}) (*struct{ Body wxview.Forecast }, error) {
			l, err := loc(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			ms, err := parseMetrics(in.Metrics, weather.ScopePoint, weather.ScopeDaily)
			if err != nil {
				return nil, err
			}
			fc, err := w.View.Forecast(ctx, l, wxview.ForecastOptions{Provider: in.Provider, Hours: in.Hours, Days: in.Days, Metrics: ms, Units: in.units(ctx, w)})
			return &struct{ Body wxview.Forecast }{fc}, err
		})
	Add(ops, huma.Operation{OperationID: "compare-forecasts", Method: http.MethodGet, Path: "/locations/{id}/compare", Summary: "Forecasts of every provider side by side", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			ID     string `path:"id"`
			Metric string `query:"metric" default:"temperature"`
			Hours  int    `query:"hours" minimum:"1" maximum:"240" default:"72"`
		}) (*struct{ Body wxview.Comparison }, error) {
			l, err := loc(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			cmp, err := w.View.Compare(ctx, l, weather.Metric(in.Metric), in.Hours)
			return &struct{ Body wxview.Comparison }{cmp}, err
		})
	Add(ops, huma.Operation{OperationID: "get-history", Method: http.MethodGet, Path: "/locations/{id}/history", Summary: "Past weather: hourly observations or daily summaries", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			LocQuery
			From            string   `query:"from" required:"true" doc:"First local date"`
			To              string   `query:"to" required:"true" doc:"Last local date"`
			Resolution      string   `query:"resolution" enum:"hourly,daily" default:"daily"`
			Provider        string   `query:"provider"`
			Metrics         []string `query:"metrics" explode:"false"`
			Classifications []string `query:"classification" explode:"false" doc:"observed, modeled_current, reanalysis"`
		}) (*struct{ Body wxview.History }, error) {
			l, err := loc(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			ms, err := parseMetrics(in.Metrics, weather.ScopePoint, weather.ScopeDaily)
			if err != nil {
				return nil, err
			}
			o := wxview.HistoryOptions{From: in.From, To: in.To, Resolution: in.Resolution, Provider: in.Provider, Metrics: ms, Units: in.units(ctx, w)}
			for _, c := range in.Classifications {
				o.Classifications = append(o.Classifications, weather.Classification(c))
			}
			h, err := w.View.History(ctx, l, o)
			return &struct{ Body wxview.History }{h}, err
		})
	Add(ops, huma.Operation{OperationID: "get-statistics", Method: http.MethodGet, Path: "/locations/{id}/statistics", Summary: "Statistics of a period", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			LocQuery
			From     string   `query:"from" required:"true"`
			To       string   `query:"to" required:"true"`
			Provider string   `query:"provider"`
			Metrics  []string `query:"metrics" explode:"false"`
		}) (*struct{ Body wxview.Statistics }, error) {
			l, err := loc(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			ms, err := parseMetrics(in.Metrics, weather.ScopeDaily)
			if err != nil {
				return nil, err
			}
			st, err := w.View.Statistics(ctx, l, in.From, in.To, in.Provider, ms, in.units(ctx, w))
			return &struct{ Body wxview.Statistics }{st}, err
		})
	Add(ops, huma.Operation{OperationID: "get-accuracy", Method: http.MethodGet, Path: "/locations/{id}/accuracy", Summary: "Forecast accuracy by provider and lead time", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			ID     string `path:"id"`
			Metric string `query:"metric" default:"temperature"`
			From   string `query:"from" required:"true"`
			To     string `query:"to" required:"true"`
		}) (*struct{ Body wxview.Accuracy }, error) {
			l, err := loc(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			acc, err := w.View.Accuracy(ctx, l, weather.Metric(in.Metric), in.From, in.To)
			return &struct{ Body wxview.Accuracy }{acc}, err
		})
	Add(ops, huma.Operation{OperationID: "get-air-quality", Method: http.MethodGet, Path: "/locations/{id}/air", Summary: "Air quality and pollen", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			ID    string `path:"id"`
			Hours int    `query:"hours" minimum:"1" maximum:"120" default:"48"`
		}) (*struct{ Body wxview.Air }, error) {
			l, err := loc(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			air, err := w.View.AirQuality(ctx, l, in.Hours, nil)
			return &struct{ Body wxview.Air }{air}, err
		})
	Add(ops, huma.Operation{OperationID: "list-snapshots", Method: http.MethodGet, Path: "/locations/{id}/snapshots", Summary: "Stored forecasts of a provider", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			ID       string    `path:"id"`
			Provider string    `query:"provider" required:"true"`
			From     time.Time `query:"from"`
			To       time.Time `query:"to"`
			Limit    int       `query:"limit" minimum:"1" maximum:"500" default:"50"`
		}) (*List[wxstore.Snapshot], error) {
			l, err := loc(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			p, err := w.Catalog.Provider(ctx, in.Provider)
			if err != nil {
				return nil, err
			}
			to := in.To
			if to.IsZero() {
				to = time.Now()
			}
			items, err := w.Wx.Snapshots(ctx, l.ID, p.ID, in.From, to, max(in.Limit, 1))
			return listOf(items), err
		})
	Add(ops, huma.Operation{OperationID: "get-forecast-at", Method: http.MethodGet, Path: "/locations/{id}/forecast-at", Summary: "The forecast as it was at a past time", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			LocQuery
			Provider string    `query:"provider"`
			At       time.Time `query:"at" required:"true"`
			Hours    int       `query:"hours" minimum:"1" maximum:"384" default:"48"`
		}) (*struct{ Body wxview.Forecast }, error) {
			l, err := loc(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			fc, err := w.View.ForecastAt(ctx, l, in.Provider, in.At, wxview.ForecastOptions{Hours: in.Hours, Days: 16, Units: in.units(ctx, w)})
			return &struct{ Body wxview.Forecast }{fc}, err
		})
	Add(ops, huma.Operation{OperationID: "get-forecast-changes", Method: http.MethodGet, Path: "/locations/{id}/forecast-changes",
		Summary: "How a provider's forecast changed", Description: "Compares the latest forecast with the one in force at since (default: the previous distinct forecast), " +
			"hour by hour: the largest changes and the hours the forecast moved most.", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			LocQuery
			Provider string    `query:"provider" doc:"Provider slug; default the preferred forecast source"`
			Since    time.Time `query:"since" doc:"Default: the previous distinct forecast"`
			Metrics  []string  `query:"metrics" explode:"false" doc:"Point metrics; default temperature, precipitation, precipitation_probability, wind_speed"`
			Hours    int       `query:"hours" minimum:"1" maximum:"240" default:"48"`
		}) (*struct{ Body wxview.Changes }, error) {
			l, err := loc(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			ms, err := parseMetrics(in.Metrics, weather.ScopePoint)
			if err != nil {
				return nil, err
			}
			var since *time.Time
			if !in.Since.IsZero() {
				since = &in.Since
			}
			ch, err := w.View.ForecastChanges(ctx, l, in.Provider, since, ms, in.Hours, in.units(ctx, w))
			return &struct{ Body wxview.Changes }{ch}, err
		})
	Add(ops, huma.Operation{OperationID: "get-nearby", Method: http.MethodGet, Path: "/locations/{id}/nearby",
		Summary: "What sensors near a location read", Description: "The latest readings of road weather stations and river gauges " +
			"within a radius of the location, nearest first: extra local numbers (the road's surface, the river's level), not the " +
			"location's own conditions.", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			LocQuery
			RadiusKm float64  `query:"radius_km" minimum:"0.5" maximum:"25" default:"10" doc:"How far from the location"`
			Kinds    []string `query:"kinds" explode:"false" enum:"road,river" doc:"Kinds of sensor; default all"`
			PerKind  int      `query:"per_kind" minimum:"0" maximum:"50" default:"5" doc:"At most this many of each kind, nearest first; 0: all"`
		}) (*struct{ Body wxview.Nearby }, error) {
			l, err := loc(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			kinds := make([]weather.SensorKind, 0, len(in.Kinds))
			for _, k := range in.Kinds {
				kinds = append(kinds, weather.SensorKind(k))
			}
			n, err := w.View.Nearby(ctx, l, wxview.NearbyQuery{RadiusM: in.RadiusKm * 1000, Kinds: kinds, PerKind: in.PerKind}, in.units(ctx, w))
			return &struct{ Body wxview.Nearby }{n}, err
		})
	Add(ops, huma.Operation{OperationID: "get-nearby-sensor", Method: http.MethodGet, Path: "/locations/{id}/nearby/{provider}/{code}",
		Summary: "A nearby sensor's readings over time", Description: "The readings of one sensor near the location (within 25 km), " +
			"oldest first: a river's level over the last days, a road's surface temperature overnight.", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			LocQuery
			Provider string `path:"provider" doc:"Provider slug"`
			Code     string `path:"code" doc:"The sensor's code"`
			Hours    int    `query:"hours" minimum:"1" maximum:"2160" default:"48" doc:"How far back"`
		}) (*struct{ Body wxview.SensorHistory }, error) {
			l, err := loc(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			now := time.Now()
			h, err := w.View.SensorHistory(ctx, l, in.Provider, in.Code, now.Add(-time.Duration(in.Hours)*time.Hour), now, in.units(ctx, w))
			return &struct{ Body wxview.SensorHistory }{h}, err
		})
	Add(ops, huma.Operation{OperationID: "get-sun", Method: http.MethodGet, Path: "/locations/{id}/sun", Summary: "Sunrise and sunset", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			ID   string `path:"id"`
			Date string `query:"date" doc:"First local date; default today"`
			Days int    `query:"days" minimum:"1" maximum:"366" default:"7"`
		}) (*List[weather.SunTimes], error) {
			l, err := loc(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			date := in.Date
			if date == "" {
				date = weather.LocalDate(time.Now(), l.Zone())
			}
			start, _, err := weather.DayBounds(date, l.Zone())
			if err != nil {
				return nil, apperr.New(apperr.CodeInvalid, "date must be a local date")
			}
			var out []weather.SunTimes
			for i := range max(in.Days, 1) {
				st, err := weather.Sun(start.AddDate(0, 0, i).Format(weather.DateLayout), l.Latitude, l.Longitude, l.Zone())
				if err != nil {
					return nil, err
				}
				out = append(out, st)
			}
			return listOf(out), nil
		})
	Add(ops, huma.Operation{OperationID: "list-metrics", Method: http.MethodGet, Path: "/metrics", Summary: "The metrics Cirrus knows", Tags: tags}, read,
		func(context.Context, *struct{}) (*List[weather.MetricInfo], error) {
			var out []weather.MetricInfo
			for _, s := range []weather.Scope{weather.ScopePoint, weather.ScopeDaily, weather.ScopeAir} {
				for _, m := range weather.Metrics(s) {
					out = append(out, weather.MustInfo(m))
				}
			}
			return listOf(out), nil
		})
}

func (w Weather) addCollection(ops *Operations) {
	read, manage, tags := Can(identity.WeatherRead), Can(identity.LocationsManage), []string{"Collection"}
	Add(ops, huma.Operation{OperationID: "list-jobs", Method: http.MethodGet, Path: "/jobs", Summary: "List collection jobs", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			Location string `query:"location" doc:"Only one location's (ID or slug)"`
		}) (*List[collector.Job], error) {
			id := ""
			if in.Location != "" {
				l, err := w.Catalog.Location(ctx, in.Location)
				if err != nil {
					return nil, err
				}
				id = l.ID
			}
			items, err := w.Collector.Jobs(ctx, id)
			return listOf(items), err
		})
	Add(ops, huma.Operation{OperationID: "run-jobs", Method: http.MethodPost, Path: "/jobs/run", Summary: "Collect now", Tags: tags}, manage,
		func(ctx context.Context, in *struct {
			Body struct {
				Location string `json:"location,omitempty" doc:"Only this location"`
				Provider string `json:"provider,omitempty" doc:"Only this provider"`
			}
		}) (*struct {
			Body struct {
				Jobs int `json:"jobs"`
			}
		}, error) {
			var lid, pid string
			if in.Body.Location != "" {
				l, err := w.Catalog.Location(ctx, in.Body.Location)
				if err != nil {
					return nil, err
				}
				lid = l.ID
			}
			if in.Body.Provider != "" {
				p, err := w.Catalog.Provider(ctx, in.Body.Provider)
				if err != nil {
					return nil, err
				}
				pid = p.ID
			}
			n, err := w.Collector.RunNow(ctx, lid, pid)
			out := &struct {
				Body struct {
					Jobs int `json:"jobs"`
				}
			}{}
			out.Body.Jobs = n
			return out, err
		})
	Add(ops, huma.Operation{OperationID: "list-backfills", Method: http.MethodGet, Path: "/backfills", Summary: "List backfills", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			Location string `query:"location"`
		}) (*List[collector.Backfill], error) {
			id := ""
			if in.Location != "" {
				l, err := w.Catalog.Location(ctx, in.Location)
				if err != nil {
					return nil, err
				}
				id = l.ID
			}
			items, err := w.Collector.Backfills(ctx, id)
			return listOf(items), err
		})
	Add(ops, huma.Operation{OperationID: "start-backfill", Method: http.MethodPost, Path: "/backfills", Summary: "Fetch past data of a location",
		Description: "Fetched a day (observations) or a week (modeled history) at a time, within the provider's limits.", Tags: tags,
		DefaultStatus: http.StatusCreated}, manage,
		func(ctx context.Context, in *struct {
			Body struct {
				Location   string              `json:"location"`
				Provider   string              `json:"provider"`
				Capability provider.Capability `json:"capability" enum:"historical_observations,historical_modeled"`
				From       string              `json:"from" doc:"First local date"`
				To         string              `json:"to" doc:"Last local date"`
			}
		}) (*struct{ Body collector.Backfill }, error) {
			l, err := w.Catalog.ActiveLocation(ctx, in.Body.Location)
			if err != nil {
				return nil, err
			}
			p, err := w.Catalog.Provider(ctx, in.Body.Provider)
			if err != nil {
				return nil, err
			}
			b, err := w.Collector.StartBackfill(ctx, l, p, in.Body.Capability, in.Body.From, in.Body.To)
			return &struct{ Body collector.Backfill }{b}, err
		})
	Add(ops, huma.Operation{OperationID: "cancel-backfill", Method: http.MethodPost, Path: "/backfills/{id}/cancel", Summary: "Stop a backfill", Tags: tags}, manage,
		func(ctx context.Context, in *ByID) (*struct{ Body collector.Backfill }, error) {
			b, err := w.Collector.CancelBackfill(ctx, in.ID)
			return &struct{ Body collector.Backfill }{b}, err
		})
}

func (w Weather) addAlerts(ops *Operations) {
	read, tags := Can(identity.WeatherRead), []string{"Warnings"}
	Add(ops, huma.Operation{OperationID: "list-alerts", Method: http.MethodGet, Path: "/alerts", Summary: "List official warnings", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			Location string    `query:"location"`
			InForce  bool      `query:"in_force" doc:"Only upcoming and active warnings"`
			Since    time.Time `query:"since"`
			Limit    int       `query:"limit" minimum:"1" maximum:"1000" default:"200"`
		}) (*List[alerts.Alert], error) {
			f := alerts.Filter{InForce: in.InForce, Since: in.Since, Limit: in.Limit}
			if in.Location != "" {
				l, err := w.Catalog.Location(ctx, in.Location)
				if err != nil {
					return nil, err
				}
				f.LocationIDs = []string{l.ID}
			}
			items, err := w.Alerts.List(ctx, f)
			return listOf(items), err
		})
	Add(ops, huma.Operation{OperationID: "get-alert", Method: http.MethodGet, Path: "/alerts/{id}", Summary: "Get a warning with its history", Tags: tags}, read,
		func(ctx context.Context, in *ByID) (*struct {
			Body struct {
				Alert   alerts.Alert          `json:"alert"`
				History []alerts.HistoryEntry `json:"history"`
			}
		}, error) {
			a, err := w.Alerts.Get(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			h, err := w.Alerts.History(ctx, a.ID)
			out := &struct {
				Body struct {
					Alert   alerts.Alert          `json:"alert"`
					History []alerts.HistoryEntry `json:"history"`
				}
			}{}
			out.Body.Alert, out.Body.History = a, h
			return out, err
		})
}

func (w Weather) addRules(ops *Operations) {
	read, manage, tags := Can(identity.RulesRead), Can(identity.RulesManage), []string{"Rules"}
	Add(ops, huma.Operation{OperationID: "list-rules", Method: http.MethodGet, Path: "/rules", Summary: "List rules", Tags: tags}, read,
		func(ctx context.Context, _ *struct{}) (*List[rules.Rule], error) {
			items, err := w.Rules.List(ctx)
			return listOf(items), err
		})
	Add(ops, huma.Operation{OperationID: "get-rule", Method: http.MethodGet, Path: "/rules/{id}", Summary: "Get a rule", Tags: tags}, read,
		func(ctx context.Context, in *ByID) (*Versioned[rules.Rule], error) {
			return versioned(w.Rules.Get(ctx, in.ID))
		})
	Add(ops, huma.Operation{OperationID: "create-rule", Method: http.MethodPost, Path: "/rules", Summary: "Add a rule", Tags: tags, DefaultStatus: http.StatusCreated}, manage,
		func(ctx context.Context, in *struct{ Body rules.Input }) (*Versioned[rules.Rule], error) {
			return versioned(w.Rules.Create(ctx, in.Body))
		})
	Add(ops, huma.Operation{OperationID: "update-rule", Method: http.MethodPut, Path: "/rules/{id}", Summary: "Change a rule",
		Description: "Changing the definition starts every location's state afresh.", Tags: tags}, manage,
		func(ctx context.Context, in *struct {
			ByID
			humakit.IfMatchInput
			Body rules.Input
		}) (*Versioned[rules.Rule], error) {
			return versioned(w.Rules.Update(ctx, in.ID, in.Body, matches[rules.Rule](in.IfMatchInput)))
		})
	Add(ops, huma.Operation{OperationID: "delete-rule", Method: http.MethodDelete, Path: "/rules/{id}", Summary: "Remove a rule", Tags: tags}, manage,
		func(ctx context.Context, in *ByID) (*struct{}, error) { return nil, w.Rules.Delete(ctx, in.ID) })
	Add(ops, huma.Operation{OperationID: "test-rule", Method: http.MethodPost, Path: "/rules/test", Summary: "Evaluate a definition now, without effects",
		Description: "Nothing is stored or published.", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			Body struct {
				Definition rules.Definition `json:"definition"`
				Locations  []string         `json:"locations,omitempty" doc:"Default: every saved location"`
			}
		}) (*List[rules.TestResult], error) {
			items, err := w.Rules.Test(ctx, in.Body.Definition, in.Body.Locations)
			return listOf(items), err
		})
	Add(ops, huma.Operation{OperationID: "evaluate-rules", Method: http.MethodPost, Path: "/rules/evaluate", Summary: "Evaluate every rule now", Tags: tags}, manage,
		func(ctx context.Context, _ *struct{}) (*struct{}, error) { return nil, w.Rules.Evaluate(ctx, "") })
	Add(ops, huma.Operation{OperationID: "list-rule-states", Method: http.MethodGet, Path: "/rule-states", Summary: "Rules' states per location", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			Rule     string `query:"rule"`
			Location string `query:"location"`
		}) (*List[rules.State], error) {
			lid := ""
			if in.Location != "" {
				l, err := w.Catalog.Location(ctx, in.Location)
				if err != nil {
					return nil, err
				}
				lid = l.ID
			}
			items, err := w.Rules.States(ctx, in.Rule, lid)
			return listOf(items), err
		})
	Add(ops, huma.Operation{OperationID: "list-rule-history", Method: http.MethodGet, Path: "/rule-history", Summary: "Rules' state changes, newest first", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			Rule  string `query:"rule"`
			Limit int    `query:"limit" minimum:"1" maximum:"1000" default:"200"`
		}) (*List[rules.HistoryEntry], error) {
			items, err := w.Rules.History(ctx, in.Rule, in.Limit)
			return listOf(items), err
		})
}
