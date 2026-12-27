package terralink

import (
	"context"
	"slices"
	"strings"

	"github.com/aurimasniekis/terraform-provider-terralink/sdk/link"
	"github.com/aurimasniekis/terraform-provider-terralink/sdk/schema"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/identity"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
)

// slugPattern is the pattern of every slug.
const slugPattern = `^[a-z0-9][a-z0-9_-]{0,62}$`

func capabilityNames(caps []provider.Capability) string {
	out := make([]string, 0, len(caps))
	for _, c := range caps {
		out = append(out, string(c))
	}
	return strings.Join(out, ", ")
}

//nolint:gochecknoglobals // read-only table
var privacyDocs = map[string]string{
	catalog.PrivacyExact:       "MCP clients and published events may show the exact coordinates (a client's own disclosure level still applies).",
	catalog.PrivacyApproximate: "Coordinates are shown rounded to about 1 km.",
	catalog.PrivacyPrivate:     "Coordinates are never shown outside management.",
}

func locationSchema() schema.Resource {
	keep := &schema.KeepPrior{}
	return schema.Resource{
		Docs: schema.Docs{
			Summary:  "A saved location: a place Cirrus collects weather for, keeps the history of, and lets rules, webhooks and MCP clients use.",
			Category: "Locations",
			DescriptionMD: "Cirrus binds each location to the nearest stations, forecast places and warning areas of every usable provider. " +
				"`sources` chooses, per capability, the providers that answer first (the others follow as fallbacks); `collection` " +
				"limits what is collected from a provider for this location.\n\n" +
				"Changing `slug` keeps the old slug as an alias (listed in `aliases`), so rules, webhooks, links and MCP clients " +
				"that name it keep working.\n\n" +
				"**Destroying the resource removes the location but keeps its weather history**, as Remove in the web app does: " +
				"collection stops and the location is hidden. Creating a location with the same slug again (for example after " +
				"`terraform destroy` and `terraform apply`) brings it back, with the same ID and all its history. Only a person " +
				"deletes history for good, in the web app.",
			Examples: []schema.Example{{Title: "Home, with MET Norway answering forecasts first", HCL: `resource "tl_cirrus_location" "home" {
  name      = "Home"
  slug      = "home"
  latitude  = 54.6872
  longitude = 25.2797
  timezone  = "Europe/Vilnius"
  privacy   = "private"
  tags      = ["family"]
  sources = {
    hourly_forecast = [tl_cirrus_provider.met_norway.slug, "open-meteo"]
  }
}`}},
			Notes: []schema.Note{
				{Kind: "note", MD: "Destroying a location never deletes its history: re-creating the same slug revives it with the same ID and history."},
				{Kind: "note", MD: "Locations are always saved locations. A temporary location an MCP client made becomes a saved one when it is imported and changed."},
			},
		},
		Identity:  schema.Identity{Attributes: []string{"id"}, ImportIDDescription: "the location's ID, slug or former slug"},
		Lifecycle: schema.Lifecycle{Update: true, Import: true},
		Attributes: map[string]*schema.Attribute{
			"id": {Type: schema.TypeString, Computed: true, Stable: true, Description: "The location's ID; it stays the same when a removed location is brought back."},
			"slug": {Type: schema.TypeString, Optional: true, Computed: true, KeepPrior: keep, Validators: &schema.Validators{Pattern: slugPattern},
				Description: "A unique short name; unset: made from the name when created. A new slug keeps the old one as an alias."},
			"aliases": {Type: schema.TypeList, Element: &schema.TypeSpec{Type: schema.TypeString}, Computed: true, KeepPrior: &schema.KeepPrior{UnlessChanged: []string{"slug"}},
				Description: "Former slugs, which still name the location."},
			"name":        {Type: schema.TypeString, Required: true, Validators: &schema.Validators{MinLength: ptr(int64(1)), MaxLength: ptr(int64(100))}, Description: "A name for people."},
			"description": {Type: schema.TypeString, Optional: true, Validators: &schema.Validators{MaxLength: ptr(int64(1000))}, Description: "What the place is."},
			"latitude":    {Type: schema.TypeNumber, Required: true, Description: "Degrees north, -90 to 90."},
			"longitude":   {Type: schema.TypeNumber, Required: true, Description: "Degrees east, -180 to 180."},
			"elevation":   {Type: schema.TypeNumber, Optional: true, Description: "Metres above sea level; unset: the providers' own."},
			"timezone": {Type: schema.TypeString, Optional: true, Computed: true, KeepPrior: keep,
				Description: "An IANA zone such as Europe/Vilnius; unset: the general settings' zone when created, then kept."},
			"country": {Type: schema.TypeString, Optional: true, Computed: true, KeepPrior: &schema.KeepPrior{UnlessChanged: []string{"latitude", "longitude"}},
				Validators:  &schema.Validators{Pattern: `^[A-Z]{2}$`},
				Description: "ISO 3166-1 alpha-2 code, such as LT; unset: found from the coordinates (in Europe), else none."},
			"admin": {Type: schema.TypeString, Optional: true, Validators: &schema.Validators{MaxLength: ptr(int64(100))}, Description: "The region or municipality, for people."},
			"privacy": {Type: schema.TypeString, Optional: true, Computed: true, Default: catalog.PrivacyApproximate,
				Validators:  &schema.Validators{OneOf: []string{catalog.PrivacyExact, catalog.PrivacyApproximate, catalog.PrivacyPrivate}, OneOfDocs: privacyDocs},
				Description: "How precisely the coordinates are disclosed: exact, approximate or private."},
			"tags":    {Type: schema.TypeSet, Element: &schema.TypeSpec{Type: schema.TypeString}, Optional: true, Description: "Labels of 1 to 50 characters, to group locations."},
			"collect": {Type: schema.TypeBool, Optional: true, Computed: true, Default: true, Description: "Collect weather for the location."},
			"sources": {Type: schema.TypeMap, Element: &schema.TypeSpec{Type: schema.TypeList, Element: &schema.TypeSpec{Type: schema.TypeString}}, Optional: true,
				Description: "Capability → provider slugs in order of preference: the first available one answers, the next are fallbacks; " +
					"providers left out follow by rank. Capabilities: " + capabilityNames(provider.Collected) + "."},
			"collection": {Type: schema.TypeMap, Element: &schema.TypeSpec{Type: schema.TypeSet, Element: &schema.TypeSpec{Type: schema.TypeString}}, Optional: true,
				Description: "Provider slug → the capabilities collected from it for this location; providers left out collect all they offer."},
			"position": {Type: schema.TypeInt64, Optional: true, Computed: true, KeepPrior: keep, Description: "Order in lists; unset: after the others when created, then kept."},
		},
	}
}

type locationState struct {
	ID          string              `json:"id"`
	Slug        *string             `json:"slug"`
	Aliases     []string            `json:"aliases"`
	Name        string              `json:"name"`
	Description *string             `json:"description"`
	Latitude    float64             `json:"latitude"`
	Longitude   float64             `json:"longitude"`
	Elevation   *float64            `json:"elevation"`
	Timezone    *string             `json:"timezone"`
	Country     *string             `json:"country"`
	Admin       *string             `json:"admin"`
	Privacy     string              `json:"privacy"`
	Tags        []string            `json:"tags"`
	Collect     bool                `json:"collect"`
	Sources     map[string][]string `json:"sources"`
	Collection  map[string][]string `json:"collection"`
	Position    *int64              `json:"position"`
}

// optionalMap is an optional map attribute: null while the configuration has
// none and the server has none either.
func optionalMap[V any](server map[string]V, prior map[string]V) map[string]V {
	if len(server) == 0 && prior == nil {
		return nil
	}
	if server == nil {
		return map[string]V{}
	}
	return server
}

func locationOf(l catalog.Location, prior locationState) locationState {
	s := locationState{ID: l.ID, Slug: ptr(l.Slug), Aliases: l.Aliases, Name: l.Name, Description: optStr(l.Description, prior.Description),
		Latitude: l.Latitude, Longitude: l.Longitude, Elevation: l.Elevation, Timezone: ptr(l.Timezone), Country: optStr(l.Country, prior.Country),
		Admin: optStr(l.Admin, prior.Admin), Privacy: l.Privacy, Tags: optionalList(l.Tags, prior.Tags), Collect: l.Collect,
		Position: ptr(int64(l.Position))}
	if s.Aliases == nil {
		s.Aliases = []string{}
	}
	sources := map[string][]string{}
	for c, list := range l.Sources {
		sources[string(c)] = list
	}
	s.Sources = optionalMap(sources, prior.Sources)
	collection := map[string][]string{}
	for slug, caps := range l.Collection {
		list := make([]string, 0, len(caps))
		for _, c := range caps {
			list = append(list, string(c))
		}
		collection[slug] = list
	}
	s.Collection = optionalMap(collection, prior.Collection)
	return s
}

func locationInput(c locationState) (catalog.LocationInput, error) {
	for attr, v := range map[string]string{"name": c.Name, "description": deref(c.Description), "admin": deref(c.Admin), "timezone": deref(c.Timezone)} {
		if err := noSpaces(attr, v); err != nil {
			return catalog.LocationInput{}, err
		}
	}
	for _, t := range c.Tags {
		if strings.TrimSpace(t) != t || t == "" || len(t) > 50 {
			return catalog.LocationInput{}, link.InvalidArgument("/tags", "the tag "+`"`+t+`"`+" is empty, too long or starts or ends with spaces",
				"Tags are 1 to 50 characters.")
		}
	}
	in := catalog.LocationInput{Slug: deref(c.Slug), Name: c.Name, Description: deref(c.Description), Latitude: c.Latitude, Longitude: c.Longitude,
		Elevation: c.Elevation, Timezone: deref(c.Timezone), Country: deref(c.Country), Admin: deref(c.Admin), Kind: catalog.KindSaved,
		Privacy: c.Privacy, Tags: slices.Clone(c.Tags), Collect: ptr(c.Collect)}
	if c.Position != nil {
		in.Position = ptr(int(*c.Position))
	}
	if c.Sources != nil {
		in.Sources = map[provider.Capability][]string{}
		for k, list := range c.Sources {
			if list == nil {
				list = []string{}
			}
			in.Sources[provider.Capability(k)] = list
		}
	}
	if c.Collection != nil {
		in.Collection = map[string][]provider.Capability{}
		for slug, caps := range c.Collection {
			list := []provider.Capability{}
			for _, cp := range caps {
				list = append(list, provider.Capability(cp))
			}
			in.Collection[slug] = list
		}
	}
	return in, nil
}

type locationHandler struct{ *handlers }

// mayRead checks the permission to read a location: the exact coordinates of
// a private one need locations:manage.
func (h *locationHandler) mayRead(ctx context.Context, l catalog.Location) error {
	if l.Privacy == catalog.PrivacyPrivate {
		_, err := h.allow(ctx, identity.LocationsManage)
		return err
	}
	return nil
}

func (h *locationHandler) Create(ctx context.Context, req *link.CreateRequest) (*link.CreateResponse, error) {
	ctx, err := h.allow(ctx, identity.LocationsManage)
	if err != nil {
		return nil, err
	}
	var cfg locationState
	if err := req.Planned.Decode(&cfg); err != nil {
		return nil, err
	}
	in, err := locationInput(cfg)
	if err != nil {
		return nil, err
	}
	// A removed location with the slug comes back with its ID and history.
	l, err := h.s.Catalog.CreateLocation(ctx, in)
	if err != nil {
		return nil, h.fail(ctx, "create a location", err, locationSchema().Attributes)
	}
	// A location brought back keeps its old position; put the configured one.
	if cfg.Position != nil && int64(l.Position) != *cfg.Position {
		in.Slug = l.Slug
		if l, err = h.s.Catalog.UpdateLocation(ctx, l.ID, in, nil); err != nil {
			return nil, h.fail(ctx, "position a location", err, locationSchema().Attributes)
		}
	}
	run(h.s.Hooks.Locations)
	return &link.CreateResponse{State: locationOf(l, cfg)}, nil
}

func (h *locationHandler) Read(ctx context.Context, req *link.ReadRequest) (*link.ReadResponse, error) {
	ctx, err := h.allow(ctx, identity.WeatherRead)
	if err != nil {
		return nil, err
	}
	var prior locationState
	if err := req.Prior.Decode(&prior); err != nil {
		return nil, err
	}
	ref := prior.ID
	if ref == "" {
		ref = deref(prior.Slug)
	}
	l, err := h.s.Catalog.Location(ctx, ref)
	if err != nil {
		return nil, h.fail(ctx, "read a location", err, nil)
	}
	if l.RemovedAt != nil {
		return nil, link.NotFound("the location %s was removed; its history is kept, and creating it again brings it back", l.Slug)
	}
	if err := h.mayRead(ctx, l); err != nil {
		return nil, err
	}
	return &link.ReadResponse{State: locationOf(l, prior)}, nil
}

func (h *locationHandler) Update(ctx context.Context, req *link.UpdateRequest) (*link.UpdateResponse, error) {
	ctx, err := h.allow(ctx, identity.LocationsManage)
	if err != nil {
		return nil, err
	}
	var cfg, prior locationState
	if err := req.Planned.Decode(&cfg); err != nil {
		return nil, err
	}
	if err := req.Prior.Decode(&prior); err != nil {
		return nil, err
	}
	in, err := locationInput(cfg)
	if err != nil {
		return nil, err
	}
	if in.Timezone == "" {
		in.Timezone = deref(prior.Timezone)
	}
	// A new slug keeps the old one as an alias.
	l, err := h.s.Catalog.UpdateLocation(ctx, prior.ID, in, nil)
	if err != nil {
		return nil, h.fail(ctx, "change a location", err, locationSchema().Attributes)
	}
	run(h.s.Hooks.Locations)
	return &link.UpdateResponse{State: locationOf(l, cfg)}, nil
}

// Delete removes the location and keeps its history: never a purge.
func (h *locationHandler) Delete(ctx context.Context, req *link.DeleteRequest) error {
	ctx, err := h.allow(ctx, identity.LocationsManage)
	if err != nil {
		return err
	}
	id, _ := req.Prior.String("id")
	if err := h.s.Catalog.RemoveLocation(ctx, id); err != nil {
		return h.fail(ctx, "remove a location", err, nil)
	}
	run(h.s.Hooks.Locations)
	return nil
}

func (h *locationHandler) Import(ctx context.Context, req *link.ImportRequest) (*link.ImportResponse, error) {
	ctx, err := h.allow(ctx, identity.WeatherRead)
	if err != nil {
		return nil, err
	}
	l, err := h.s.Catalog.Location(ctx, req.ID)
	if err != nil {
		return nil, h.fail(ctx, "import a location", err, nil)
	}
	if l.RemovedAt != nil {
		return nil, link.NotFound("the location %s was removed; create it with the same slug to bring it back with its history", l.Slug)
	}
	if err := h.mayRead(ctx, l); err != nil {
		return nil, err
	}
	return &link.ImportResponse{State: locationOf(l, locationState{})}, nil
}

// ---- Data source ------------------------------------------------------------

func locationsSchema() schema.DataSource {
	return schema.DataSource{
		Docs: schema.Docs{
			Summary:       "The saved locations.",
			Category:      "Locations",
			DescriptionMD: "Removed locations and the temporary ones MCP clients make are left out. Coordinates are not listed.",
			Examples: []schema.Example{{Title: "Slugs of the family's locations", HCL: `data "tl_cirrus_locations" "family" {
  tag = "family"
}

output "family" {
  value = [for l in data.tl_cirrus_locations.family.locations : l.slug]
}`}},
		},
		Attributes: map[string]*schema.Attribute{
			"tag": {Type: schema.TypeString, Optional: true, Description: "Only the locations with this tag."},
			"locations": {Type: schema.TypeNested, Nesting: schema.NestingList, Computed: true, Description: "The locations, in their order.",
				Attributes: map[string]*schema.Attribute{
					"id":       {Type: schema.TypeString, Computed: true, Description: "The location's ID."},
					"slug":     {Type: schema.TypeString, Computed: true, Description: "The location's slug."},
					"name":     {Type: schema.TypeString, Computed: true, Description: "A name for people."},
					"timezone": {Type: schema.TypeString, Computed: true, Description: "The IANA zone."},
					"country":  {Type: schema.TypeString, Computed: true, Description: "ISO 3166-1 alpha-2 code, or empty."},
					"privacy":  {Type: schema.TypeString, Computed: true, Description: "exact, approximate or private."},
					"collect":  {Type: schema.TypeBool, Computed: true, Description: "Weather is collected."},
					"tags":     {Type: schema.TypeList, Element: &schema.TypeSpec{Type: schema.TypeString}, Computed: true, Description: "The tags."},
				}},
		},
	}
}

type locationItem struct {
	ID       string   `json:"id"`
	Slug     string   `json:"slug"`
	Name     string   `json:"name"`
	Timezone string   `json:"timezone"`
	Country  string   `json:"country"`
	Privacy  string   `json:"privacy"`
	Collect  bool     `json:"collect"`
	Tags     []string `json:"tags"`
}

type locationsSource struct{ *handlers }

func (h *locationsSource) Read(ctx context.Context, req *link.DataSourceReadRequest) (*link.DataSourceReadResponse, error) {
	ctx, err := h.allow(ctx, identity.WeatherRead)
	if err != nil {
		return nil, err
	}
	var cfg struct {
		Tag *string `json:"tag"`
	}
	if err := req.Config.Decode(&cfg); err != nil {
		return nil, err
	}
	list, err := h.s.Catalog.Locations(ctx, catalog.LocationFilter{Kind: catalog.KindSaved})
	if err != nil {
		return nil, h.fail(ctx, "list locations", err, nil)
	}
	items := make([]locationItem, 0, len(list))
	for _, l := range list {
		if cfg.Tag != nil && *cfg.Tag != "" && !slices.Contains(l.Tags, *cfg.Tag) {
			continue
		}
		tags := l.Tags
		if tags == nil {
			tags = []string{}
		}
		items = append(items, locationItem{ID: l.ID, Slug: l.Slug, Name: l.Name, Timezone: l.Timezone, Country: l.Country, Privacy: l.Privacy,
			Collect: l.Collect, Tags: tags})
	}
	return &link.DataSourceReadResponse{State: map[string]any{"tag": cfg.Tag, "locations": items}}, nil
}
