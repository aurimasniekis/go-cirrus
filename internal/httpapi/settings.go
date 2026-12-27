package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/aurimasniekis/go-x/humakit"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/identity"
	"github.com/aurimasniekis/go-cirrus/internal/publish"
	"github.com/aurimasniekis/go-cirrus/internal/settings"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
)

// addSection declares reading and replacing one settings section; changed
// runs after a successful change.
func addSection[T settings.Section](ops *Operations, st *store.Store, path, summary string, changed func()) {
	read, manage, tags := Can(identity.SettingsRead), Can(identity.SettingsManage), []string{"Settings"}
	if path == "pulse" {
		read, manage = Can(identity.PublishingRead), Can(identity.PublishingManage)
	}
	Add(ops, huma.Operation{OperationID: "get-settings-" + path, Method: http.MethodGet, Path: "/settings/" + path, Summary: "Get " + summary, Tags: tags}, read,
		func(ctx context.Context, _ *struct{}) (*Versioned[T], error) {
			return versioned(settings.Get[T](ctx, st.Read()))
		})
	Add(ops, huma.Operation{OperationID: "update-settings-" + path, Method: http.MethodPut, Path: "/settings/" + path, Summary: "Change " + summary, Tags: tags}, manage,
		func(ctx context.Context, in *struct {
			humakit.IfMatchInput
			Body T
		}) (*Versioned[T], error) {
			v, err := settings.Put(ctx, st, in.Body, matches[T](in.IfMatchInput))
			if err == nil && changed != nil {
				changed()
			}
			return versioned(v, err)
		})
}

// SettingsHooks run after a section changes.
type SettingsHooks struct {
	// General runs after the general settings changed: the operator
	// contact goes into the User-Agent sent to providers.
	General    func()
	Collection func()
	Pulse      func()
	Network    func()
}

// AddSettings declares the settings sections and display preferences.
func AddSettings(ops *Operations, st *store.Store, h SettingsHooks) {
	addSection[settings.General](ops, st, "general", "general settings", h.General)
	addSection[settings.Units](ops, st, "units", "display units", nil)
	addSection[settings.Collection](ops, st, "collection", "collection settings", h.Collection)
	addSection[settings.Retention](ops, st, "retention", "retention settings", nil)
	addSection[settings.Pulse](ops, st, "pulse", "the Pulse connection", h.Pulse)
	addSection[settings.Network](ops, st, "network", "outbound network rules (provider endpoints and webhooks)", h.Network)
	Add(ops, huma.Operation{OperationID: "get-preferences", Method: http.MethodGet, Path: "/preferences", Summary: "Display preferences",
		Description: "Service name, time zone, formats and units, for everyone who may see weather.", Tags: []string{"Settings"}},
		Can(identity.WeatherRead),
		func(ctx context.Context, _ *struct{}) (*struct{ Body Preferences }, error) {
			g, err := settings.Get[settings.General](ctx, st.Read())
			if err != nil {
				return nil, err
			}
			u, err := settings.Get[settings.Units](ctx, st.Read())
			if err != nil {
				return nil, err
			}
			return &struct{ Body Preferences }{Preferences{ServiceName: g.ServiceName, Timezone: g.Timezone, DefaultLocation: g.DefaultLocation,
				DateFormat: g.DateFormat, TimeFormat: g.TimeFormat, WeekStart: g.WeekStart, Units: u.Prefs(), UnitPreset: u.Preset}}, nil
		})
}

// Preferences are the display settings.
type Preferences struct {
	ServiceName     string            `json:"service_name"`
	Timezone        string            `json:"timezone"`
	DefaultLocation string            `json:"default_location"`
	DateFormat      string            `json:"date_format" enum:"iso,eu,us"`
	TimeFormat      string            `json:"time_format" enum:"24h,12h"`
	WeekStart       string            `json:"week_start" enum:"monday,sunday,saturday"`
	UnitPreset      string            `json:"unit_preset"`
	Units           weather.UnitPrefs `json:"units"`
}

// Publishing is what the publishing operations need.
type Publishing struct {
	Store     *store.Store
	Catalog   *catalog.Catalog
	Pulse     *publish.Pulse
	Webhooks  *publish.Webhooks
	Publisher *publish.Publisher
}

type webhookCreated struct {
	Body struct {
		Webhook publish.Webhook `json:"webhook"`
		Secret  string          `json:"secret" doc:"Signing secret; shown only now"`
	}
}

// AddPublishing declares Pulse status, webhooks and the event log.
func AddPublishing(ops *Operations, p Publishing) {
	read, manage, tags := Can(identity.PublishingRead), Can(identity.PublishingManage), []string{"Publishing"}
	Add(ops, huma.Operation{OperationID: "list-event-types", Method: http.MethodGet, Path: "/publishing/event-types", Summary: "List published event types", Tags: tags}, read,
		func(context.Context, *struct{}) (*List[publish.TypeInfo], error) {
			return listOf(append([]publish.TypeInfo(nil), publish.Types...)), nil
		})
	Add(ops, huma.Operation{OperationID: "get-pulse-status", Method: http.MethodGet, Path: "/publishing/pulse", Summary: "Pulse connection and outbox", Tags: tags}, read,
		func(ctx context.Context, _ *struct{}) (*struct{ Body publish.PulseStatus }, error) {
			return &struct{ Body publish.PulseStatus }{p.Pulse.Status(ctx)}, nil
		})
	Add(ops, huma.Operation{OperationID: "test-pulse", Method: http.MethodPost, Path: "/publishing/pulse/test", Summary: "Connect to Pulse with the current settings", Tags: tags}, manage,
		func(ctx context.Context, _ *struct{}) (*struct{ Body publish.PulseStatus }, error) {
			s, err := p.Pulse.Test(ctx)
			return &struct{ Body publish.PulseStatus }{s}, err
		})
	Add(ops, huma.Operation{OperationID: "list-published-events", Method: http.MethodGet, Path: "/publishing/events", Summary: "List recently published events", Tags: tags}, read,
		func(ctx context.Context, in *struct {
			Location string `query:"location"`
			Limit    int    `query:"limit" minimum:"1" maximum:"500" default:"100"`
		}) (*List[publish.Published], error) {
			id := ""
			if in.Location != "" {
				l, err := p.Catalog.Location(ctx, in.Location)
				if err != nil {
					return nil, err
				}
				id = l.ID
			}
			items, err := p.Publisher.List(ctx, id, in.Limit)
			return listOf(items), err
		})
	tags = []string{"Webhooks"}
	Add(ops, huma.Operation{OperationID: "list-webhooks", Method: http.MethodGet, Path: "/webhooks", Summary: "List webhooks", Tags: tags}, read,
		func(ctx context.Context, _ *struct{}) (*List[publish.Webhook], error) {
			items, err := p.Webhooks.List(ctx)
			return listOf(items), err
		})
	Add(ops, huma.Operation{OperationID: "create-webhook", Method: http.MethodPost, Path: "/webhooks", Summary: "Add a webhook",
		Description: "Deliveries are signed with HMAC-SHA256 (Cirrus-Signature). Private and loopback addresses are refused unless allowed in Settings → Network.",
		Tags:        tags, DefaultStatus: http.StatusCreated}, manage,
		func(ctx context.Context, in *struct{ Body publish.WebhookInput }) (*webhookCreated, error) {
			h, secret, err := p.Webhooks.Create(ctx, in.Body)
			out := &webhookCreated{}
			out.Body.Webhook, out.Body.Secret = h, secret
			return out, err
		})
	Add(ops, huma.Operation{OperationID: "get-webhook", Method: http.MethodGet, Path: "/webhooks/{id}", Summary: "Get a webhook", Tags: tags}, read,
		func(ctx context.Context, in *ByID) (*Versioned[publish.Webhook], error) {
			return versioned(p.Webhooks.Get(ctx, in.ID))
		})
	Add(ops, huma.Operation{OperationID: "update-webhook", Method: http.MethodPut, Path: "/webhooks/{id}", Summary: "Change a webhook", Tags: tags}, manage,
		func(ctx context.Context, in *struct {
			ByID
			humakit.IfMatchInput
			Body publish.WebhookInput
		}) (*Versioned[publish.Webhook], error) {
			return versioned(p.Webhooks.Update(ctx, in.ID, in.Body, matches[publish.Webhook](in.IfMatchInput)))
		})
	Add(ops, huma.Operation{OperationID: "delete-webhook", Method: http.MethodDelete, Path: "/webhooks/{id}", Summary: "Remove a webhook", Tags: tags}, manage,
		func(ctx context.Context, in *ByID) (*struct{}, error) { return nil, p.Webhooks.Delete(ctx, in.ID) })
	Add(ops, huma.Operation{OperationID: "rotate-webhook-secret", Method: http.MethodPost, Path: "/webhooks/{id}/rotate-secret", Summary: "Replace a webhook's signing secret", Tags: tags}, manage,
		func(ctx context.Context, in *ByID) (*struct {
			Body struct {
				Secret string `json:"secret"`
			}
		}, error) {
			s, err := p.Webhooks.RotateSecret(ctx, in.ID)
			out := &struct {
				Body struct {
					Secret string `json:"secret"`
				}
			}{}
			out.Body.Secret = s
			return out, err
		})
	Add(ops, huma.Operation{OperationID: "test-webhook", Method: http.MethodPost, Path: "/webhooks/{id}/test", Summary: "Send a test delivery", Tags: tags}, manage,
		func(ctx context.Context, in *ByID) (*struct{ Body publish.Delivery }, error) {
			d, err := p.Webhooks.Test(ctx, in.ID)
			return &struct{ Body publish.Delivery }{d}, err
		})
	Add(ops, huma.Operation{OperationID: "list-webhook-deliveries", Method: http.MethodGet, Path: "/webhooks/{id}/deliveries", Summary: "List a webhook's deliveries", Tags: tags}, read,
		func(ctx context.Context, in *ByID) (*List[publish.Delivery], error) {
			h, err := p.Webhooks.Get(ctx, in.ID)
			if err != nil {
				return nil, err
			}
			items, err := p.Webhooks.Deliveries(ctx, h.ID, 100)
			return listOf(items), err
		})
	Add(ops, huma.Operation{OperationID: "redeliver-webhook-delivery", Method: http.MethodPost, Path: "/webhook-deliveries/{id}/redeliver", Summary: "Send a delivery again", Tags: tags}, manage,
		func(ctx context.Context, in *ByID) (*struct{ Body publish.Delivery }, error) {
			d, err := p.Webhooks.Redeliver(ctx, in.ID)
			return &struct{ Body publish.Delivery }{d}, err
		})
}
