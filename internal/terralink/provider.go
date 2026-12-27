package terralink

import (
	"context"
	"time"

	"github.com/aurimasniekis/terraform-provider-terralink/sdk/link"
	"github.com/aurimasniekis/terraform-provider-terralink/sdk/schema"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/identity"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
)

func providerSchema() schema.Resource {
	keep := &schema.KeepPrior{}
	keyChange := &schema.KeepPrior{UnlessChanged: []string{"api_key_version"}}
	opt := func(t, desc string) *schema.Attribute {
		return &schema.Attribute{Type: t, Optional: true, Description: desc}
	}
	return schema.Resource{
		Docs: schema.Docs{
			Summary:  "A provider instance: a weather service Cirrus collects from, with its configuration and API key.",
			Category: "Providers",
			DescriptionMD: "`type` is the adapter, such as `open_meteo`, `met_norway`, `meteo_lt` or `meteoalarm`; the " +
				"`tl_cirrus_provider_types` data source lists those this Cirrus has and what each offers. Several instances " +
				"of one type can exist, such as two Open-Meteo instances with different models.\n\n" +
				"The API key goes in `api_key`, a write-only attribute: Terraform sends it but never stores it, and Cirrus never " +
				"returns it (`has_api_key` and `api_key_hint` show that one is stored). Terraform cannot see a changed write-only " +
				"value, so raise `api_key_version` to send `api_key` again; raising it with `api_key` unset removes the stored key.\n\n" +
				"Some providers, such as MET Norway, may only be used once a person has read and accepted their terms of service: " +
				"Cirrus records who accepted and when, and the instance stays unusable until then. `accept_terms = true` is that " +
				"acceptance, recorded with the owner of the API token Terraform uses: set it only when that person has read " +
				"the terms (`terms_url` of `tl_cirrus_provider_types`). An acceptance cannot be taken back by unsetting it.\n\n" +
				"Destroying the resource removes the instance with its bindings and jobs; collected weather stays in the history.",
			Examples: []schema.Example{
				{Title: "MET Norway, its terms accepted", HCL: `resource "tl_cirrus_provider" "met_norway" {
  type         = "met_norway"
  accept_terms = true # recorded as accepted by the API token's owner
}`},
				{Title: "Open-Meteo with a commercial key and the ECMWF model", HCL: `resource "tl_cirrus_provider" "open_meteo_ecmwf" {
  type            = "open_meteo"
  slug            = "open-meteo-ecmwf"
  name            = "Open-Meteo (ECMWF)"
  api_key         = var.open_meteo_key
  api_key_version = 1
  config = {
    endpoint     = "https://customer-api.open-meteo.com"
    model        = "ecmwf_ifs025"
    capabilities = ["hourly_forecast", "daily_forecast"]
    intervals    = { hourly_forecast = 60 }
  }
}`},
			},
			Notes: []schema.Note{{Kind: "note", MD: "Accepting a provider's terms is a person's decision. Terraform applying `accept_terms = true` counts as the API token's owner accepting them, and the audit log says so."}},
		},
		Identity:  schema.Identity{Attributes: []string{"id"}, ImportIDDescription: "the provider's ID or slug"},
		Lifecycle: schema.Lifecycle{Update: true, Import: true},
		Attributes: map[string]*schema.Attribute{
			"id": {Type: schema.TypeString, Computed: true, Stable: true, Description: "The provider's ID."},
			"slug": {Type: schema.TypeString, Optional: true, Computed: true, KeepPrior: keep, Validators: &schema.Validators{Pattern: slugPattern},
				Description: "A unique short name, which locations' sources use; unset: made from the type when created, such as open-meteo."},
			"type": {Type: schema.TypeString, Required: true, ReplaceOnChange: true, Validators: &schema.Validators{Pattern: `^[a-z][a-z0-9_]*$`},
				Description: "The adapter, such as open_meteo; the tl_cirrus_provider_types data source lists them. Changing it replaces the instance."},
			"name": {Type: schema.TypeString, Optional: true, Computed: true, KeepPrior: keep, Validators: &schema.Validators{MinLength: ptr(int64(1)), MaxLength: ptr(int64(100))},
				Description: "A name for people; unset: the provider's own name when created."},
			"enabled": {Type: schema.TypeBool, Optional: true, Computed: true, Default: true, Description: "Collect from the instance."},
			"config": {Type: schema.TypeNested, Nesting: schema.NestingSingle, Optional: true,
				Description: "How the instance is used; what it leaves out takes the provider's defaults.",
				Attributes: map[string]*schema.Attribute{
					"endpoint":             opt(schema.TypeString, "API base URL, for a self-hosted or commercial endpoint; unset: the public one. A private address must be allowed in the network settings."),
					"air_quality_endpoint": opt(schema.TypeString, "Air quality API base URL; unset: the public one."),
					"model":                opt(schema.TypeString, "Weather model, for providers that offer several."),
					"countries":            {Type: schema.TypeList, Element: &schema.TypeSpec{Type: schema.TypeString}, Optional: true, Description: "Warning feeds to read, as upper-case ISO 3166-1 alpha-2 codes; unset: those of the locations."},
					"language":             opt(schema.TypeString, "Preferred language of warning texts, such as en or lt."),
					"timeout_seconds":      opt(schema.TypeInt64, "Seconds each request may take, up to 120; unset: 20."),
					"rate_per_minute":      opt(schema.TypeNumber, "Requests a minute, up to 6000; unset: the provider's terms."),
					"intervals":            {Type: schema.TypeMap, Element: &schema.TypeSpec{Type: schema.TypeInt64}, Optional: true, Description: "Capability → collection interval in minutes (1 to 10080)."},
					"capabilities":         {Type: schema.TypeSet, Element: &schema.TypeSpec{Type: schema.TypeString}, Optional: true, Description: "The capabilities used; unset: all the provider offers."},
				}},
			"api_key": {Type: schema.TypeString, Optional: true, Sensitive: true, WriteOnly: true, Validators: &schema.Validators{MaxLength: ptr(int64(500))},
				Description: "The provider's API key, sent when the instance is created and whenever api_key_version changes. Never stored by Terraform nor returned by Cirrus."},
			"api_key_version": {Type: schema.TypeInt64, Optional: true, Description: "Raise it to send api_key again; with api_key unset, the stored key is removed."},
			"has_api_key":     {Type: schema.TypeBool, Computed: true, KeepPrior: keyChange, Description: "A key is stored."},
			"api_key_hint":    {Type: schema.TypeString, Computed: true, KeepPrior: keyChange, Description: "The stored key's last characters."},
			"accept_terms": {Type: schema.TypeBool, Optional: true,
				Description: "The API token's owner has read and accepts the provider's terms of service, recorded with their name. Unsetting it does not withdraw an acceptance."},
			"terms_accepted_at": {Type: schema.TypeString, Computed: true, KeepPrior: &schema.KeepPrior{UnlessChanged: []string{"accept_terms"}},
				Description: "When the terms were accepted, RFC 3339; null: not accepted."},
			"terms_accepted_by": {Type: schema.TypeString, Computed: true, KeepPrior: &schema.KeepPrior{UnlessChanged: []string{"accept_terms"}},
				Description: "Who accepted the terms."},
			"usable": {Type: schema.TypeBool, Computed: true, KeepPrior: &schema.KeepPrior{UnlessChanged: []string{"enabled", "accept_terms", "api_key_version"}},
				Description: "The instance can be used now: enabled, with a key when it needs one, its terms accepted when they must be."},
			"problem": {Type: schema.TypeString, Computed: true, KeepPrior: &schema.KeepPrior{UnlessChanged: []string{"enabled", "accept_terms", "api_key_version"}},
				Description: "Why the instance cannot be used; empty when it can."},
		},
	}
}

type providerConfigBlock struct {
	Endpoint           *string          `json:"endpoint"`
	AirQualityEndpoint *string          `json:"air_quality_endpoint"`
	Model              *string          `json:"model"`
	Countries          []string         `json:"countries"`
	Language           *string          `json:"language"`
	TimeoutSeconds     *int64           `json:"timeout_seconds"`
	RatePerMinute      *float64         `json:"rate_per_minute"`
	Intervals          map[string]int64 `json:"intervals"`
	Capabilities       []string         `json:"capabilities"`
}

type providerState struct {
	ID              string               `json:"id"`
	Slug            *string              `json:"slug"`
	Type            string               `json:"type"`
	Name            *string              `json:"name"`
	Enabled         bool                 `json:"enabled"`
	Config          *providerConfigBlock `json:"config"`
	APIKeyVersion   *int64               `json:"api_key_version"`
	HasAPIKey       bool                 `json:"has_api_key"`
	APIKeyHint      string               `json:"api_key_hint"`
	AcceptTerms     *bool                `json:"accept_terms"`
	TermsAcceptedAt *string              `json:"terms_accepted_at"`
	TermsAcceptedBy *string              `json:"terms_accepted_by"`
	Usable          bool                 `json:"usable"`
	Problem         string               `json:"problem"`
}

// optNum is an optional number in the prior's form: 0 stays 0 when it was
// configured so, else zero is null.
func optNum[T int64 | float64](server T, prior *T) *T {
	if prior != nil && *prior == server {
		return prior
	}
	if server == 0 {
		return nil
	}
	return &server
}

func configOf(c provider.Config, prior *providerConfigBlock) *providerConfigBlock {
	empty := c.Endpoint == "" && c.AirQualityEndpoint == "" && c.Model == "" && len(c.Countries) == 0 && c.Language == "" &&
		c.TimeoutSeconds == 0 && c.RatePerMinute == 0 && len(c.Intervals) == 0 && len(c.Capabilities) == 0
	if empty && prior == nil {
		return nil
	}
	p := prior
	if p == nil {
		p = &providerConfigBlock{}
	}
	b := &providerConfigBlock{Endpoint: optStr(c.Endpoint, p.Endpoint), AirQualityEndpoint: optStr(c.AirQualityEndpoint, p.AirQualityEndpoint),
		Model: optStr(c.Model, p.Model), Countries: optionalList(c.Countries, p.Countries), Language: optStr(c.Language, p.Language),
		TimeoutSeconds: optNum(int64(c.TimeoutSeconds), p.TimeoutSeconds), RatePerMinute: optNum(c.RatePerMinute, p.RatePerMinute)}
	intervals := map[string]int64{}
	for k, v := range c.Intervals {
		intervals[string(k)] = int64(v)
	}
	b.Intervals = optionalMap(intervals, p.Intervals)
	caps := make([]string, 0, len(c.Capabilities))
	for _, k := range c.Capabilities {
		caps = append(caps, string(k))
	}
	b.Capabilities = optionalList(caps, p.Capabilities)
	return b
}

func configInput(b *providerConfigBlock) (provider.Config, error) {
	var c provider.Config
	if b == nil {
		return c, nil
	}
	for _, cc := range b.Countries {
		if len(cc) != 2 || cc[0] < 'A' || cc[0] > 'Z' || cc[1] < 'A' || cc[1] > 'Z' {
			return c, link.InvalidArgument("/config/countries", `"`+cc+`" is not an upper-case two-letter country code`, "Write countries such as LT.")
		}
	}
	c = provider.Config{Endpoint: deref(b.Endpoint), AirQualityEndpoint: deref(b.AirQualityEndpoint), Model: deref(b.Model), Countries: b.Countries,
		Language: deref(b.Language)}
	if b.TimeoutSeconds != nil {
		c.TimeoutSeconds = int(*b.TimeoutSeconds)
	}
	if b.RatePerMinute != nil {
		c.RatePerMinute = *b.RatePerMinute
	}
	if b.Intervals != nil {
		c.Intervals = map[provider.Capability]int{}
		for k, v := range b.Intervals {
			c.Intervals[provider.Capability(k)] = int(v)
		}
	}
	for _, k := range b.Capabilities {
		c.Capabilities = append(c.Capabilities, provider.Capability(k))
	}
	return c, nil
}

func providerOf(p catalog.Provider, prior providerState) providerState {
	s := providerState{ID: p.ID, Slug: ptr(p.Slug), Type: p.Type, Name: ptr(p.Name), Enabled: p.Enabled, Config: configOf(p.Config, prior.Config),
		APIKeyVersion: prior.APIKeyVersion, HasAPIKey: p.HasAPIKey, APIKeyHint: p.APIKeyHint, AcceptTerms: prior.AcceptTerms,
		TermsAcceptedBy: str(p.TermsAcceptedBy), Usable: p.Usable, Problem: p.Problem}
	if p.TermsAcceptedAt != nil {
		s.TermsAcceptedAt = ptr(p.TermsAcceptedAt.UTC().Format(time.RFC3339))
	} else if prior.AcceptTerms != nil && *prior.AcceptTerms {
		// Terraform accepted the terms but they are not: apply accepts again.
		s.AcceptTerms = ptr(false)
	}
	return s
}

func providerInput(c providerState) (catalog.ProviderInput, error) {
	if err := noSpaces("name", deref(c.Name)); err != nil {
		return catalog.ProviderInput{}, err
	}
	cfg, err := configInput(c.Config)
	if err != nil {
		return catalog.ProviderInput{}, err
	}
	return catalog.ProviderInput{Slug: deref(c.Slug), Type: c.Type, Name: deref(c.Name), Enabled: ptr(c.Enabled), Config: cfg,
		AcceptTerms: c.AcceptTerms != nil && *c.AcceptTerms}, nil
}

// apiKey is the write-only key in a request's configuration.
func apiKey(config configDecoder) string {
	var c struct {
		APIKey *string `json:"api_key"`
	}
	_ = config.Decode(&c)
	return deref(c.APIKey)
}

type providerHandler struct{ *handlers }

func (h *providerHandler) Create(ctx context.Context, req *link.CreateRequest) (*link.CreateResponse, error) {
	ctx, err := h.allow(ctx, identity.ProvidersManage)
	if err != nil {
		return nil, err
	}
	var cfg providerState
	if err := req.Planned.Decode(&cfg); err != nil {
		return nil, err
	}
	in, err := providerInput(cfg)
	if err != nil {
		return nil, err
	}
	in.APIKey = apiKey(req.Config)
	p, err := h.s.Catalog.CreateProvider(ctx, in)
	if err != nil {
		return nil, h.fail(ctx, "create a provider", err, providerSchema().Attributes)
	}
	run(h.s.Hooks.Locations)
	return &link.CreateResponse{State: providerOf(p, cfg)}, nil
}

func (h *providerHandler) Read(ctx context.Context, req *link.ReadRequest) (*link.ReadResponse, error) {
	ctx, err := h.allow(ctx, identity.WeatherRead)
	if err != nil {
		return nil, err
	}
	var prior providerState
	if err := req.Prior.Decode(&prior); err != nil {
		return nil, err
	}
	ref := prior.ID
	if ref == "" {
		ref = deref(prior.Slug)
	}
	p, err := h.s.Catalog.Provider(ctx, ref)
	if err != nil {
		return nil, h.fail(ctx, "read a provider", err, nil)
	}
	return &link.ReadResponse{State: providerOf(p, prior)}, nil
}

func (h *providerHandler) Update(ctx context.Context, req *link.UpdateRequest) (*link.UpdateResponse, error) {
	ctx, err := h.allow(ctx, identity.ProvidersManage)
	if err != nil {
		return nil, err
	}
	var cfg, prior providerState
	if err := req.Planned.Decode(&cfg); err != nil {
		return nil, err
	}
	if err := req.Prior.Decode(&prior); err != nil {
		return nil, err
	}
	in, err := providerInput(cfg)
	if err != nil {
		return nil, err
	}
	if in.Slug == "" {
		in.Slug = deref(prior.Slug)
	}
	if in.Name == "" {
		in.Name = deref(prior.Name)
	}
	// A write-only key is sent again only when its version changes.
	if deref64(cfg.APIKeyVersion) != deref64(prior.APIKeyVersion) {
		if key := apiKey(req.Config); key != "" {
			in.APIKey = key
		} else {
			in.ClearAPIKey = true
		}
	}
	p, err := h.s.Catalog.UpdateProvider(ctx, prior.ID, in, nil)
	if err != nil {
		return nil, h.fail(ctx, "change a provider", err, providerSchema().Attributes)
	}
	run(h.s.Hooks.Locations)
	return &link.UpdateResponse{State: providerOf(p, cfg)}, nil
}

func (h *providerHandler) Delete(ctx context.Context, req *link.DeleteRequest) error {
	ctx, err := h.allow(ctx, identity.ProvidersManage)
	if err != nil {
		return err
	}
	id, _ := req.Prior.String("id")
	if err := h.s.Catalog.DeleteProvider(ctx, id); err != nil {
		return h.fail(ctx, "remove a provider", err, nil)
	}
	run(h.s.Hooks.Locations)
	return nil
}

func (h *providerHandler) Import(ctx context.Context, req *link.ImportRequest) (*link.ImportResponse, error) {
	ctx, err := h.allow(ctx, identity.WeatherRead)
	if err != nil {
		return nil, err
	}
	p, err := h.s.Catalog.Provider(ctx, req.ID)
	if err != nil {
		return nil, h.fail(ctx, "import a provider", err, nil)
	}
	return &link.ImportResponse{State: providerOf(p, providerState{})}, nil
}

// ---- Data sources -------------------------------------------------------------

func providersSchema() schema.DataSource {
	return schema.DataSource{
		Docs: schema.Docs{
			Summary:  "The provider instances Cirrus collects from.",
			Category: "Providers",
			Examples: []schema.Example{{Title: "Providers that cannot be used, and why", HCL: `data "tl_cirrus_providers" "all" {}

output "unusable" {
  value = { for p in data.tl_cirrus_providers.all.providers : p.slug => p.problem if !p.usable }
}`}},
		},
		Attributes: map[string]*schema.Attribute{
			"providers": {Type: schema.TypeNested, Nesting: schema.NestingList, Computed: true, Description: "The instances, by name.",
				Attributes: map[string]*schema.Attribute{
					"id":      {Type: schema.TypeString, Computed: true, Description: "The instance's ID."},
					"slug":    {Type: schema.TypeString, Computed: true, Description: "The instance's slug."},
					"type":    {Type: schema.TypeString, Computed: true, Description: "The adapter, such as open_meteo."},
					"name":    {Type: schema.TypeString, Computed: true, Description: "A name for people."},
					"enabled": {Type: schema.TypeBool, Computed: true, Description: "The instance is enabled."},
					"usable":  {Type: schema.TypeBool, Computed: true, Description: "The instance can be used now."},
					"problem": {Type: schema.TypeString, Computed: true, Description: "Why it cannot be used, or empty."},
					"health":  {Type: schema.TypeString, Computed: true, Description: "unknown, ok, degraded or failing."},
				}},
		},
	}
}

type providerItem struct {
	ID      string `json:"id"`
	Slug    string `json:"slug"`
	Type    string `json:"type"`
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
	Usable  bool   `json:"usable"`
	Problem string `json:"problem"`
	Health  string `json:"health"`
}

type providersSource struct{ *handlers }

func (h *providersSource) Read(ctx context.Context, _ *link.DataSourceReadRequest) (*link.DataSourceReadResponse, error) {
	ctx, err := h.allow(ctx, identity.WeatherRead)
	if err != nil {
		return nil, err
	}
	list, err := h.s.Catalog.Providers(ctx)
	if err != nil {
		return nil, h.fail(ctx, "list providers", err, nil)
	}
	items := make([]providerItem, 0, len(list))
	for _, p := range list {
		items = append(items, providerItem{ID: p.ID, Slug: p.Slug, Type: p.Type, Name: p.Name, Enabled: p.Enabled, Usable: p.Usable, Problem: p.Problem,
			Health: p.Health})
	}
	return &link.DataSourceReadResponse{State: map[string]any{"providers": items}}, nil
}

func providerTypesSchema() schema.DataSource {
	return schema.DataSource{
		Docs: schema.Docs{
			Summary:  "The kinds of provider this Cirrus supports, and what each offers.",
			Category: "Providers",
			Examples: []schema.Example{{Title: "Providers whose terms a person must accept", HCL: `data "tl_cirrus_provider_types" "all" {}

output "terms" {
  value = { for t in data.tl_cirrus_provider_types.all.types : t.type => t.terms_url if t.terms_acceptance }
}`}},
		},
		Attributes: map[string]*schema.Attribute{
			"types": {Type: schema.TypeNested, Nesting: schema.NestingList, Computed: true, Description: "The adapters, by name.",
				Attributes: map[string]*schema.Attribute{
					"type":             {Type: schema.TypeString, Computed: true, Description: "The adapter, for tl_cirrus_provider's type."},
					"name":             {Type: schema.TypeString, Computed: true, Description: "The provider's name."},
					"description":      {Type: schema.TypeString, Computed: true, Description: "What the provider is."},
					"website":          {Type: schema.TypeString, Computed: true, Description: "The provider's website."},
					"terms_url":        {Type: schema.TypeString, Computed: true, Description: "The provider's terms of service."},
					"coverage":         {Type: schema.TypeString, Computed: true, Description: "Where the provider has data."},
					"credentials":      {Type: schema.TypeString, Computed: true, Description: "Whether it takes an API key: none, optional or required."},
					"terms_acceptance": {Type: schema.TypeBool, Computed: true, Description: "A person must accept the terms before an instance is used."},
					"capabilities":     {Type: schema.TypeList, Element: &schema.TypeSpec{Type: schema.TypeString}, Computed: true, Description: "What the provider offers."},
					"models":           {Type: schema.TypeList, Element: &schema.TypeSpec{Type: schema.TypeString}, Computed: true, Description: "Selectable weather models, for config.model."},
				}},
		},
	}
}

type providerTypeItem struct {
	Type            string   `json:"type"`
	Name            string   `json:"name"`
	Description     string   `json:"description"`
	Website         string   `json:"website"`
	TermsURL        string   `json:"terms_url"`
	Coverage        string   `json:"coverage"`
	Credentials     string   `json:"credentials"`
	TermsAcceptance bool     `json:"terms_acceptance"`
	Capabilities    []string `json:"capabilities"`
	Models          []string `json:"models"`
}

type providerTypesSource struct{ *handlers }

func (h *providerTypesSource) Read(ctx context.Context, _ *link.DataSourceReadRequest) (*link.DataSourceReadResponse, error) {
	if _, err := h.allow(ctx, identity.WeatherRead); err != nil {
		return nil, err
	}
	infos := h.s.Catalog.Registry().Infos()
	items := make([]providerTypeItem, 0, len(infos))
	for _, i := range infos {
		caps := make([]string, 0, len(i.Capabilities))
		for _, c := range i.Capabilities {
			caps = append(caps, string(c.Capability))
		}
		models := i.Models
		if models == nil {
			models = []string{}
		}
		items = append(items, providerTypeItem{Type: i.Type, Name: i.Name, Description: i.Description, Website: i.Website, TermsURL: i.TermsURL,
			Coverage: i.Coverage, Credentials: string(i.Credentials), TermsAcceptance: i.TermsAcceptance, Capabilities: caps, Models: models})
	}
	return &link.DataSourceReadResponse{State: map[string]any{"types": items}}, nil
}
