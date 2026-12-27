package terralink

import (
	"context"
	"errors"

	"github.com/aurimasniekis/terraform-provider-terralink/sdk/link"
	"github.com/aurimasniekis/terraform-provider-terralink/sdk/protocol"
	"github.com/aurimasniekis/terraform-provider-terralink/sdk/schema"

	"github.com/aurimasniekis/go-cirrus/internal/identity"
	"github.com/aurimasniekis/go-cirrus/internal/rules"
)

//nolint:gochecknoglobals // read-only list
var severities = []string{"info", "minor", "moderate", "severe", "extreme"}

func ruleSchema() schema.Resource {
	return schema.Resource{
		Docs: schema.Docs{
			Summary:  "A weather rule: conditions Cirrus evaluates at locations, triggering and resolving with hysteresis, duration and cooldown.",
			Category: "Rules",
			DescriptionMD: "`definition` is the rule's conditions as JSON, written with `jsonencode()`: the fields of the API's rule " +
				"`definition` (`match`, `conditions`, `for_minutes`, `cooldown_minutes`, `max_age_minutes`). Unknown fields are " +
				"refused. Cirrus fills defaults (such as `match = \"all\"`, or a forecast condition's `aggregation = \"max\"` and " +
				"`window_hours = 24`); writing them or not, and how the JSON is spaced, makes no difference to the plan.\n\n" +
				"Changing the definition resets the rule's states at its locations. A triggered or resolved rule publishes " +
				"`rule.triggered` and `rule.resolved` events when `publish` is on.",
			Examples: []schema.Example{{Title: "Frost tonight at home", HCL: `resource "tl_cirrus_rule" "frost" {
  name      = "Frost tonight"
  severity  = "moderate"
  locations = [tl_cirrus_location.home.slug]
  definition = jsonencode({
    conditions = [{
      source       = "forecast"
      metric       = "temperature"
      operator     = "lt"
      value        = 0
      aggregation  = "min"
      window_hours = 12
      hysteresis   = 1
    }]
    cooldown_minutes = 720
  })
}`}},
		},
		Identity:  schema.Identity{Attributes: []string{"id"}, ImportIDDescription: "the rule's ID or slug"},
		Lifecycle: schema.Lifecycle{Update: true, Import: true},
		Attributes: map[string]*schema.Attribute{
			"id": {Type: schema.TypeString, Computed: true, Stable: true, Description: "The rule's ID."},
			"slug": {Type: schema.TypeString, Optional: true, Computed: true, KeepPrior: &schema.KeepPrior{}, Validators: &schema.Validators{Pattern: slugPattern},
				Description: "A unique short name, used in event subjects; unset: made from the name when created."},
			"name":        {Type: schema.TypeString, Required: true, Validators: &schema.Validators{MinLength: ptr(int64(1)), MaxLength: ptr(int64(100))}, Description: "A name for people."},
			"description": {Type: schema.TypeString, Optional: true, Validators: &schema.Validators{MaxLength: ptr(int64(1000))}, Description: "What the rule is for."},
			"enabled":     {Type: schema.TypeBool, Optional: true, Computed: true, Default: true, Description: "A disabled rule is not evaluated."},
			"locations": {Type: schema.TypeSet, Element: &schema.TypeSpec{Type: schema.TypeString}, Optional: true,
				Description: "Slugs of the locations the rule is evaluated at; unset: every saved location, those added later included."},
			"definition": {Type: schema.TypeString, Required: true, Description: "The conditions, as JSON; compared by content, not formatting."},
			"severity": {Type: schema.TypeString, Optional: true, Computed: true, Default: "info", Validators: &schema.Validators{OneOf: severities},
				Description: "How serious a trigger is, for those who consume its events: info, minor, moderate, severe or extreme."},
			"publish": {Type: schema.TypeBool, Optional: true, Computed: true, Default: true, Description: "Publish triggered and resolved events to Pulse and webhooks."},
			"summary": {Type: schema.TypeList, Element: &schema.TypeSpec{Type: schema.TypeString}, Computed: true,
				KeepPrior: &schema.KeepPrior{UnlessChanged: []string{"definition"}}, Description: "The conditions, in words."},
		},
	}
}

type ruleState struct {
	ID          string   `json:"id"`
	Slug        *string  `json:"slug"`
	Name        string   `json:"name"`
	Description *string  `json:"description"`
	Enabled     bool     `json:"enabled"`
	Locations   []string `json:"locations"`
	Definition  string   `json:"definition"`
	Severity    string   `json:"severity"`
	Publish     bool     `json:"publish"`
	Summary     []string `json:"summary"`
}

// parseDefinition reads a definition strictly, refusing unknown fields.
func parseDefinition(raw string) (rules.Definition, error) {
	var d rules.Definition
	if err := decodeStrict(raw, &d); err != nil {
		return d, link.InvalidArgument("/definition", "definition is not a rule definition", err.Error())
	}
	return d, nil
}

// definitionText is the definition as the configuration wrote it while it
// says what the rule has (formatting and defaults aside), else the rule's
// definition as JSON, which shows as a difference to put back.
func definitionText(server rules.Definition, prior string) string {
	want := canonical(server)
	if prior != "" {
		if d, err := parseDefinition(prior); err == nil && d.Validate() == nil && canonical(d) == want {
			return prior
		}
	}
	return want
}

func ruleOf(r rules.Rule, prior ruleState, idx locationIndex) ruleState {
	s := ruleState{ID: r.ID, Slug: ptr(r.Slug), Name: r.Name, Description: optStr(r.Description, prior.Description), Enabled: r.Enabled,
		Definition: definitionText(r.Definition, prior.Definition), Severity: r.Severity, Publish: r.Publish, Summary: r.Summary}
	if s.Summary == nil {
		s.Summary = []string{}
	}
	s.Locations = optionalList(idx.refs(r.Locations, prior.Locations), prior.Locations)
	return s
}

func ruleInput(c ruleState, idx locationIndex) (rules.Input, error) {
	if err := noSpaces("name", c.Name); err != nil {
		return rules.Input{}, err
	}
	def, err := parseDefinition(c.Definition)
	if err != nil {
		return rules.Input{}, err
	}
	if _, err := idx.resolveAll("locations", c.Locations); err != nil {
		return rules.Input{}, err
	}
	return rules.Input{Slug: deref(c.Slug), Name: c.Name, Description: deref(c.Description), Enabled: ptr(c.Enabled), Locations: c.Locations,
		Definition: def, Severity: c.Severity, Publish: ptr(c.Publish)}, nil
}

type ruleHandler struct{ *handlers }

// failRule is fail with the definition's own field errors pointing at it.
func (h *ruleHandler) failRule(ctx context.Context, what string, err error) error {
	err = h.fail(ctx, what, err, ruleSchema().Attributes)
	var le *link.Error
	if errors.As(err, &le) && le.Code == protocol.CodeInvalidArgument && le.Path == "" {
		return le.AtPath("/definition")
	}
	return err
}

func (h *ruleHandler) Create(ctx context.Context, req *link.CreateRequest) (*link.CreateResponse, error) {
	ctx, err := h.allow(ctx, identity.RulesManage)
	if err != nil {
		return nil, err
	}
	var cfg ruleState
	if err := req.Planned.Decode(&cfg); err != nil {
		return nil, err
	}
	idx, err := h.locationIndex(ctx)
	if err != nil {
		return nil, h.fail(ctx, "list locations", err, nil)
	}
	in, err := ruleInput(cfg, idx)
	if err != nil {
		return nil, err
	}
	r, err := h.s.Rules.Create(ctx, in)
	if err != nil {
		return nil, h.failRule(ctx, "create a rule", err)
	}
	return &link.CreateResponse{State: ruleOf(r, cfg, idx)}, nil
}

func (h *ruleHandler) Read(ctx context.Context, req *link.ReadRequest) (*link.ReadResponse, error) {
	ctx, err := h.allow(ctx, identity.RulesRead)
	if err != nil {
		return nil, err
	}
	var prior ruleState
	if err := req.Prior.Decode(&prior); err != nil {
		return nil, err
	}
	ref := prior.ID
	if ref == "" {
		ref = deref(prior.Slug)
	}
	r, err := h.s.Rules.Get(ctx, ref)
	if err != nil {
		return nil, h.fail(ctx, "read a rule", err, nil)
	}
	idx, err := h.locationIndex(ctx)
	if err != nil {
		return nil, h.fail(ctx, "list locations", err, nil)
	}
	return &link.ReadResponse{State: ruleOf(r, prior, idx)}, nil
}

func (h *ruleHandler) Update(ctx context.Context, req *link.UpdateRequest) (*link.UpdateResponse, error) {
	ctx, err := h.allow(ctx, identity.RulesManage)
	if err != nil {
		return nil, err
	}
	var cfg, prior ruleState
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
	in, err := ruleInput(cfg, idx)
	if err != nil {
		return nil, err
	}
	if in.Slug == "" {
		in.Slug = deref(prior.Slug)
	}
	r, err := h.s.Rules.Update(ctx, prior.ID, in, nil)
	if err != nil {
		return nil, h.failRule(ctx, "change a rule", err)
	}
	return &link.UpdateResponse{State: ruleOf(r, cfg, idx)}, nil
}

func (h *ruleHandler) Delete(ctx context.Context, req *link.DeleteRequest) error {
	ctx, err := h.allow(ctx, identity.RulesManage)
	if err != nil {
		return err
	}
	id, _ := req.Prior.String("id")
	return h.fail(ctx, "remove a rule", h.s.Rules.Delete(ctx, id), nil)
}

func (h *ruleHandler) Import(ctx context.Context, req *link.ImportRequest) (*link.ImportResponse, error) {
	ctx, err := h.allow(ctx, identity.RulesRead)
	if err != nil {
		return nil, err
	}
	r, err := h.s.Rules.Get(ctx, req.ID)
	if err != nil {
		return nil, h.fail(ctx, "import a rule", err, nil)
	}
	idx, err := h.locationIndex(ctx)
	if err != nil {
		return nil, h.fail(ctx, "list locations", err, nil)
	}
	return &link.ImportResponse{State: ruleOf(r, ruleState{}, idx)}, nil
}
