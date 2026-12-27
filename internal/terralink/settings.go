package terralink

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"github.com/aurimasniekis/go-x/auth/rbac"

	"github.com/aurimasniekis/terraform-provider-terralink/sdk/link"
	"github.com/aurimasniekis/terraform-provider-terralink/sdk/protocol"
	"github.com/aurimasniekis/terraform-provider-terralink/sdk/schema"

	"github.com/aurimasniekis/go-cirrus/internal/identity"
	"github.com/aurimasniekis/go-cirrus/internal/settings"
	"github.com/aurimasniekis/go-cirrus/internal/store"
)

// section reads and writes one settings section as JSON.
type section struct {
	// read and manage are the permissions of the section, as in the API.
	read, manage rbac.Permission
	// secret describes the section's write-only secret, or "" when it has none.
	secret string
	// hook is what runs after the section changed.
	hook func(Hooks) func()
	// get returns the section as shown and whether its secret is stored.
	get func(ctx context.Context, st *store.Store) (any, bool, error)
	// put stores values given over the section's defaults; secret, when not
	// nil, replaces the section's secret ("" removes it).
	put func(ctx context.Context, st *store.Store, values string, secret *string) (any, bool, error)
}

func sectionOf[T settings.Section](secret string, hook func(Hooks) func()) section {
	name := settings.Name[T]()
	s := section{read: identity.SettingsRead, manage: identity.SettingsManage, secret: secret, hook: hook}
	if name == "pulse" {
		s.read, s.manage = identity.PublishingRead, identity.PublishingManage
	}
	s.get = func(ctx context.Context, st *store.Store) (any, bool, error) {
		v, err := settings.Get[T](ctx, st.Read())
		shownV, has := shown(v)
		return shownV, has, err
	}
	s.put = func(ctx context.Context, st *store.Store, values string, secret *string) (any, bool, error) {
		v := settings.Default[T]()
		if values != "" {
			if err := decodeStrict(values, &v); err != nil {
				return nil, false, link.InvalidArgument("/values", "values do not fit the "+name+" section", err.Error())
			}
		}
		if p, ok := any(&v).(*settings.Pulse); ok {
			if p.Credentials != "" || p.ClearCredentials {
				return nil, false, link.InvalidArgument("/values", "set the Pulse credentials with secret_wo", "values are kept in Terraform state; secret_wo is not.")
			}
			if secret != nil {
				p.Credentials, p.ClearCredentials = *secret, *secret == ""
			}
		}
		out, err := settings.Put(ctx, st, v, nil)
		shownV, has := shown(out)
		return shownV, has, err
	}
	return s
}

// shown is a section without what the server keeps for itself, and whether
// its secret is stored.
func shown(v any) (any, bool) {
	if p, ok := v.(settings.Pulse); ok {
		has := p.HasCredentials
		p.HasCredentials = false
		return p, has
	}
	return v, false
}

//nolint:gochecknoglobals // read-only table
var sections = map[string]section{
	"general":    sectionOf[settings.General]("", func(h Hooks) func() { return h.General }),
	"units":      sectionOf[settings.Units]("", nil),
	"collection": sectionOf[settings.Collection]("", func(h Hooks) func() { return h.Collection }),
	"retention":  sectionOf[settings.Retention]("", nil),
	"pulse":      sectionOf[settings.Pulse]("the NATS .creds file", func(h Hooks) func() { return h.Pulse }),
	"network":    sectionOf[settings.Network]("", func(h Hooks) func() { return h.Network }),
}

func sectionNames() []string {
	names := make([]string, 0, len(sections))
	for n := range sections {
		names = append(names, n)
	}
	slices.Sort(names)
	return names
}

func joinNames() string { return strings.Join(sectionNames(), ", ") }

func settingsSchema() schema.Resource {
	return schema.Resource{
		Docs: schema.Docs{
			Summary:  "One section of Cirrus's settings: " + joinNames() + ".",
			Category: "Settings",
			DescriptionMD: "`values` is the section as JSON, written with `jsonencode()`. What it leaves out takes the default, " +
				"so write only what you change. The fields are those of the API's `GET /api/v1/settings/<section>`; unknown " +
				"fields are refused. Each section exists once: creating the resource takes the section over.\n\n" +
				"**Destroying the resource leaves the section as it is**: Cirrus keeps running with the settings Terraform " +
				"applied last, and Terraform simply stops managing them.\n\n" +
				"`pulse` (which needs `publishing:manage`) has a secret, the NATS .creds file Pulse issued for Cirrus. It goes in " +
				"`secret_wo`, which Terraform does not store; raise `secret_version` to send it again, and raising it with " +
				"`secret_wo` unset removes the stored credentials.",
			Examples: []schema.Example{
				{Title: "Time zone and contact", HCL: `resource "tl_cirrus_settings" "general" {
  section = "general"
  values = jsonencode({
    timezone = "Europe/Vilnius"
    contact  = "weather@example.com"
  })
}`},
				{Title: "Imperial units", HCL: `resource "tl_cirrus_settings" "units" {
  section = "units"
  values  = jsonencode({ preset = "imperial" })
}`},
				{Title: "Pulse", HCL: `resource "tl_cirrus_settings" "pulse" {
  section        = "pulse"
  values         = jsonencode({ enabled = true, url = "tls://pulse.example.com:4222" })
  secret_wo      = file("cirrus.creds")
  secret_version = 1
}`},
			},
			Notes: []schema.Note{{Kind: "note", MD: "Destroying a settings resource does not reset the section: it keeps the values Terraform applied last."}},
		},
		Identity:  schema.Identity{Attributes: []string{"section"}, ImportIDDescription: "the section's name, such as general"},
		Lifecycle: schema.Lifecycle{Update: true, Import: true, DetachOnDelete: true},
		Attributes: map[string]*schema.Attribute{
			"section":        {Type: schema.TypeString, Required: true, ReplaceOnChange: true, Validators: &schema.Validators{OneOf: sectionNames()}, Description: "The section: " + joinNames() + "."},
			"values":         {Type: schema.TypeString, Optional: true, Description: "The section as JSON; what it leaves out takes the default."},
			"secret_wo":      {Type: schema.TypeString, Optional: true, Sensitive: true, WriteOnly: true, Description: "pulse: the NATS .creds file. Never stored by Terraform."},
			"secret_version": {Type: schema.TypeInt64, Optional: true, Description: "Raise it to send secret_wo again; with secret_wo unset, the stored secret is removed."},
			"has_secret": {Type: schema.TypeBool, Computed: true, KeepPrior: &schema.KeepPrior{UnlessChanged: []string{"secret_version"}},
				Description: "pulse: credentials are stored."},
			"effective": {Type: schema.TypeString, Computed: true, Description: "The whole section as Cirrus uses it, defaults included, as JSON."},
		},
	}
}

type settingsHandler struct{ *handlers }

type settingsState struct {
	Section       string  `json:"section"`
	Values        *string `json:"values"`
	SecretVersion *int64  `json:"secret_version"`
	HasSecret     bool    `json:"has_secret"`
	Effective     string  `json:"effective"`
}

// applied is the private state: what the server stored at the last create
// or update, so a read can tell drift from the server's own normalizing.
type applied struct {
	Stored string `json:"stored,omitempty"`
}

// stateOf describes a section. values stay as written while the section is
// what they gave; when it changed elsewhere they become the whole section,
// which shows as a difference to put back.
func stateOf(name string, cur any, has bool, prior settingsState, private applied) (settingsState, applied) {
	eff := canonical(cur)
	s := settingsState{Section: name, Values: prior.Values, SecretVersion: prior.SecretVersion, HasSecret: has, Effective: eff}
	if private.Stored != "" && private.Stored != eff {
		s.Values = &eff
	}
	return s, applied{Stored: eff}
}

func (h *settingsHandler) apply(ctx context.Context, cfg settingsState, config configDecoder, sendSecret bool) (settingsState, applied, error) {
	sec, ok := sections[cfg.Section]
	if !ok {
		return settingsState{}, applied{}, link.InvalidArgument("/section", "no such section", "One of "+joinNames()+".")
	}
	ctx, err := h.allow(ctx, sec.manage)
	if err != nil {
		return settingsState{}, applied{}, err
	}
	var c struct {
		Secret *string `json:"secret_wo"`
	}
	_ = config.Decode(&c)
	if sec.secret == "" && c.Secret != nil {
		return settingsState{}, applied{}, link.InvalidArgument("/secret_wo", "only the pulse section has a secret", "")
	}
	var secret *string
	if sendSecret && sec.secret != "" {
		secret = ptr(deref(c.Secret))
	}
	cur, has, err := sec.put(ctx, h.s.Store, deref(cfg.Values), secret)
	if err != nil {
		err = h.fail(ctx, "change settings", err, nil)
		// The service's field errors concern fields of values, or the secret.
		var le *link.Error
		if errors.As(err, &le) && le.Code == protocol.CodeInvalidArgument && le.Path == "" {
			if strings.HasPrefix(le.Summary, "credentials:") {
				err = le.AtPath("/secret_wo")
			} else {
				err = le.AtPath("/values")
			}
		}
		return settingsState{}, applied{}, err
	}
	if sec.hook != nil {
		run(sec.hook(h.s.Hooks))
	}
	s, priv := stateOf(cfg.Section, cur, has, cfg, applied{})
	return s, priv, nil
}

func (h *settingsHandler) Create(ctx context.Context, req *link.CreateRequest) (*link.CreateResponse, error) {
	var cfg settingsState
	if err := req.Planned.Decode(&cfg); err != nil {
		return nil, err
	}
	s, priv, err := h.apply(ctx, cfg, req.Config, true)
	if err != nil {
		return nil, err
	}
	return &link.CreateResponse{State: s, Private: priv}, nil
}

func (h *settingsHandler) Read(ctx context.Context, req *link.ReadRequest) (*link.ReadResponse, error) {
	var prior settingsState
	if err := req.Prior.Decode(&prior); err != nil {
		return nil, err
	}
	sec, ok := sections[prior.Section]
	if !ok {
		return nil, link.NotFound("no settings section %q", prior.Section)
	}
	ctx, err := h.allow(ctx, sec.read)
	if err != nil {
		return nil, err
	}
	cur, has, err := sec.get(ctx, h.s.Store)
	if err != nil {
		return nil, h.fail(ctx, "read settings", err, nil)
	}
	s, priv := stateOf(prior.Section, cur, has, prior, readApplied(req.Private))
	return &link.ReadResponse{State: s, Private: priv}, nil
}

func readApplied(raw []byte) applied {
	var a applied
	_ = json.Unmarshal(raw, &a)
	return a
}

func (h *settingsHandler) Update(ctx context.Context, req *link.UpdateRequest) (*link.UpdateResponse, error) {
	var cfg, prior settingsState
	if err := req.Planned.Decode(&cfg); err != nil {
		return nil, err
	}
	if err := req.Prior.Decode(&prior); err != nil {
		return nil, err
	}
	s, priv, err := h.apply(ctx, cfg, req.Config, deref64(cfg.SecretVersion) != deref64(prior.SecretVersion))
	if err != nil {
		return nil, err
	}
	return &link.UpdateResponse{State: s, Private: priv}, nil
}

// Delete leaves the section as it is: Terraform stops managing it, and
// Cirrus keeps the settings Terraform applied last.
func (h *settingsHandler) Delete(ctx context.Context, req *link.DeleteRequest) error {
	name, _ := req.Prior.String("section")
	sec, ok := sections[name]
	if !ok {
		return nil
	}
	_, err := h.allow(ctx, sec.manage)
	return err
}

func (h *settingsHandler) Import(ctx context.Context, req *link.ImportRequest) (*link.ImportResponse, error) {
	sec, ok := sections[req.ID]
	if !ok {
		return nil, link.NotFound("no settings section %q; import one of %s", req.ID, joinNames())
	}
	ctx, err := h.allow(ctx, sec.read)
	if err != nil {
		return nil, err
	}
	cur, has, err := sec.get(ctx, h.s.Store)
	if err != nil {
		return nil, h.fail(ctx, "import settings", err, nil)
	}
	eff := canonical(cur)
	return &link.ImportResponse{State: settingsState{Section: req.ID, Values: &eff, HasSecret: has, Effective: eff}, Private: applied{Stored: eff}}, nil
}
