package terralink

import (
	"context"

	"github.com/aurimasniekis/terraform-provider-terralink/sdk/link"
	"github.com/aurimasniekis/terraform-provider-terralink/sdk/schema"

	"github.com/aurimasniekis/go-cirrus/internal/identity"
	"github.com/aurimasniekis/go-cirrus/internal/publish"
)

func webhookSchema() schema.Resource {
	rotated := &schema.KeepPrior{UnlessChanged: []string{"secret_version"}}
	return schema.Resource{
		Docs: schema.Docs{
			Summary:  "A webhook: an HTTP endpoint Cirrus posts weather, warning, rule and provider events to, signed with a secret.",
			Category: "Publishing",
			DescriptionMD: "Cirrus delivers the events whose names match `event_types`, such as `alert.*`, `rule.triggered` or " +
				"`weather.precipitation_started`, of the locations in `locations`, retrying failed deliveries. Provider events " +
				"(`provider.failing`, `provider.recovered`) concern no location and reach only webhooks without `locations`. " +
				"Each delivery is signed with the webhook's secret (the `Cirrus-Signature` header, HMAC-SHA256). A destination on " +
				"a private network must be allowed in the `network` settings section first.",
			Examples: []schema.Example{{Title: "Warnings and rules at home", HCL: `resource "tl_cirrus_webhook" "automation" {
  name        = "Home automation"
  url         = "https://hooks.example.com/cirrus"
  locations   = [tl_cirrus_location.home.slug]
  event_types = ["alert.*", "rule.triggered", "weather.precipitation_started"]
}

output "webhook_secret" {
  value     = tl_cirrus_webhook.automation.secret
  sensitive = true
}`}},
			Notes: []schema.Note{{Kind: "warning", MD: "The webhook's `secret` is kept in Terraform state, which is how Terraform can hand it to the receiver. Raise `secret_version` to replace it."}},
		},
		Identity:  schema.Identity{Attributes: []string{"id"}, ImportIDDescription: "the webhook's ID or slug"},
		Lifecycle: schema.Lifecycle{Update: true, Import: true},
		Attributes: map[string]*schema.Attribute{
			"id": {Type: schema.TypeString, Computed: true, Stable: true, Description: "The webhook's ID."},
			"slug": {Type: schema.TypeString, Optional: true, Computed: true, KeepPrior: &schema.KeepPrior{},
				Validators: &schema.Validators{Pattern: `^[a-z0-9][a-z0-9_-]{0,62}$`}, Description: "A unique short name; unset: made from the name when created."},
			"name":    {Type: schema.TypeString, Required: true, Validators: &schema.Validators{MinLength: ptr(int64(1)), MaxLength: ptr(int64(100))}, Description: "A name for people."},
			"url":     {Type: schema.TypeString, Required: true, Validators: &schema.Validators{MaxLength: ptr(int64(2000))}, Description: "The http(s) address deliveries are posted to."},
			"enabled": {Type: schema.TypeBool, Optional: true, Computed: true, Default: true, Description: "A disabled webhook receives nothing."},
			"locations": {Type: schema.TypeSet, Element: &schema.TypeSpec{Type: schema.TypeString}, Optional: true,
				Description: "Slugs of the locations whose events are delivered (a former slug works too); unset: every location, and events of no location."},
			"event_types": {Type: schema.TypeSet, Element: &schema.TypeSpec{Type: schema.TypeString}, Optional: true,
				Description: "Event names or patterns, such as alert.*, rule.triggered or weather.precipitation_started; unset: all."},
			"timeout_s":      {Type: schema.TypeInt64, Optional: true, Computed: true, Default: int64(10), Validators: &schema.Validators{Min: ptr(int64(1)), Max: ptr(int64(60))}, Description: "Seconds to wait for the endpoint."},
			"max_attempts":   {Type: schema.TypeInt64, Optional: true, Computed: true, Default: int64(8), Validators: &schema.Validators{Min: ptr(int64(1)), Max: ptr(int64(20))}, Description: "Attempts before a delivery is given up."},
			"secret":         {Type: schema.TypeString, Computed: true, Sensitive: true, KeepPrior: rotated, Description: "The signing secret. Null after an import."},
			"secret_version": {Type: schema.TypeInt64, Optional: true, Description: "Raise it to replace the secret."},
			"secret_hint":    {Type: schema.TypeString, Computed: true, KeepPrior: rotated, Description: "The secret's last characters."},
		},
	}
}

type webhookState struct {
	ID            string   `json:"id"`
	Slug          *string  `json:"slug"`
	Name          string   `json:"name"`
	URL           string   `json:"url"`
	Enabled       bool     `json:"enabled"`
	Locations     []string `json:"locations"`
	EventTypes    []string `json:"event_types"`
	TimeoutS      int64    `json:"timeout_s"`
	MaxAttempts   int64    `json:"max_attempts"`
	Secret        *string  `json:"secret"`
	SecretVersion *int64   `json:"secret_version"`
	SecretHint    string   `json:"secret_hint"`
}

func webhookOf(w publish.Webhook, prior webhookState, secret *string) webhookState {
	return webhookState{ID: w.ID, Slug: ptr(w.Slug), Name: w.Name, URL: w.URL, Enabled: w.Enabled,
		Locations: optionalList(w.Locations, prior.Locations), EventTypes: optionalList(w.EventTypes, prior.EventTypes),
		TimeoutS: int64(w.TimeoutS), MaxAttempts: int64(w.MaxAttempts), Secret: secret, SecretVersion: prior.SecretVersion, SecretHint: w.SecretHint}
}

func webhookInput(c webhookState, idx locationIndex) (publish.WebhookInput, error) {
	if err := noSpaces("name", c.Name); err != nil {
		return publish.WebhookInput{}, err
	}
	// Webhooks keep location names as written: check that each names one.
	if _, err := idx.resolveAll("locations", c.Locations); err != nil {
		return publish.WebhookInput{}, err
	}
	return publish.WebhookInput{Name: c.Name, Slug: deref(c.Slug), URL: c.URL, Enabled: c.Enabled, Locations: c.Locations,
		EventTypes: c.EventTypes, TimeoutS: int(c.TimeoutS), MaxAttempts: int(c.MaxAttempts)}, nil
}

type webhookHandler struct{ *handlers }

func (h *webhookHandler) Create(ctx context.Context, req *link.CreateRequest) (*link.CreateResponse, error) {
	ctx, err := h.allow(ctx, identity.PublishingManage)
	if err != nil {
		return nil, err
	}
	var cfg webhookState
	if err := req.Planned.Decode(&cfg); err != nil {
		return nil, err
	}
	idx, err := h.locationIndex(ctx)
	if err != nil {
		return nil, h.fail(ctx, "list locations", err, nil)
	}
	in, err := webhookInput(cfg, idx)
	if err != nil {
		return nil, err
	}
	w, secret, err := h.s.Webhooks.Create(ctx, in)
	if err != nil {
		return nil, h.fail(ctx, "create a webhook", err, webhookSchema().Attributes)
	}
	return &link.CreateResponse{State: webhookOf(w, cfg, str(secret))}, nil
}

func (h *webhookHandler) Read(ctx context.Context, req *link.ReadRequest) (*link.ReadResponse, error) {
	ctx, err := h.allow(ctx, identity.PublishingRead)
	if err != nil {
		return nil, err
	}
	var prior webhookState
	if err := req.Prior.Decode(&prior); err != nil {
		return nil, err
	}
	ref := prior.ID
	if ref == "" {
		ref = deref(prior.Slug)
	}
	w, err := h.s.Webhooks.Get(ctx, ref)
	if err != nil {
		return nil, h.fail(ctx, "read a webhook", err, nil)
	}
	return &link.ReadResponse{State: webhookOf(w, prior, prior.Secret)}, nil
}

func (h *webhookHandler) Update(ctx context.Context, req *link.UpdateRequest) (*link.UpdateResponse, error) {
	ctx, err := h.allow(ctx, identity.PublishingManage)
	if err != nil {
		return nil, err
	}
	var cfg, prior webhookState
	if err := req.Planned.Decode(&cfg); err != nil {
		return nil, err
	}
	if err := req.Prior.Decode(&prior); err != nil {
		return nil, err
	}
	idx, err := h.locationIndex(ctx)
	if err != nil {
		return nil, h.fail(ctx, "list locations", err, nil)
	}
	in, err := webhookInput(cfg, idx)
	if err != nil {
		return nil, err
	}
	if in.Slug == "" {
		in.Slug = deref(prior.Slug)
	}
	w, err := h.s.Webhooks.Update(ctx, prior.ID, in, nil)
	if err != nil {
		return nil, h.fail(ctx, "change a webhook", err, webhookSchema().Attributes)
	}
	secret := prior.Secret
	if deref64(cfg.SecretVersion) != deref64(prior.SecretVersion) {
		s, err := h.s.Webhooks.RotateSecret(ctx, w.ID)
		if err != nil {
			return nil, h.fail(ctx, "replace a webhook's secret", err, nil)
		}
		if w, err = h.s.Webhooks.Get(ctx, w.ID); err != nil {
			return nil, h.fail(ctx, "read a webhook", err, nil)
		}
		secret = &s
	}
	return &link.UpdateResponse{State: webhookOf(w, cfg, secret)}, nil
}

func (h *webhookHandler) Delete(ctx context.Context, req *link.DeleteRequest) error {
	ctx, err := h.allow(ctx, identity.PublishingManage)
	if err != nil {
		return err
	}
	id, _ := req.Prior.String("id")
	return h.fail(ctx, "remove a webhook", h.s.Webhooks.Delete(ctx, id), nil)
}

func (h *webhookHandler) Import(ctx context.Context, req *link.ImportRequest) (*link.ImportResponse, error) {
	ctx, err := h.allow(ctx, identity.PublishingRead)
	if err != nil {
		return nil, err
	}
	w, err := h.s.Webhooks.Get(ctx, req.ID)
	if err != nil {
		return nil, h.fail(ctx, "import a webhook", err, nil)
	}
	return &link.ImportResponse{State: webhookOf(w, webhookState{}, nil)}, nil
}
