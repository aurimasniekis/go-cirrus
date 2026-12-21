package terralink

import (
	"context"
	"encoding/json"
	"time"

	"github.com/aurimasniekis/go-x/apperr"

	"github.com/aurimasniekis/terraform-provider-terralink/sdk/link"
	"github.com/aurimasniekis/terraform-provider-terralink/sdk/schema"

	"github.com/aurimasniekis/go-cirrus/internal/clients"
	"github.com/aurimasniekis/go-cirrus/internal/identity"
)

//nolint:gochecknoglobals // read-only table
var coordinatesDocs = map[string]string{
	clients.CoordinatesExact:       "The client sees coordinates as precisely as each location's privacy allows.",
	clients.CoordinatesApproximate: "Coordinates are rounded to about 1 km.",
	clients.CoordinatesHidden:      "The client never sees coordinates.",
}

func clientSchema() schema.Resource {
	return schema.Resource{
		Docs: schema.Docs{
			Summary:  "An MCP client: an agent that reads Cirrus's weather tools with a bearer token.",
			Category: "MCP",
			DescriptionMD: "A client sees the locations in `locations`, or every saved location with `all_locations`; with " +
				"`arbitrary_locations` it may also ask about coordinates and places that are not saved. `coordinates` is how " +
				"precisely it learns where a location is; a location's own `privacy` still applies. `history_days` limits how far " +
				"back it reads.\n\n" +
				"Creating the client issues its token, which `token` holds: Cirrus shows a token only once, so Terraform keeps it " +
				"in state to hand it to the agent. Raise `token_version` to issue a new token; the one Terraform issued before is " +
				"revoked. Tokens issued in the web app are left alone.",
			Examples: []schema.Example{{Title: "A home assistant that sees the family's locations", HCL: `resource "tl_cirrus_mcp_client" "assistant" {
  name            = "Home assistant"
  locations       = [tl_cirrus_location.home.slug, "cabin"]
  coordinates     = "hidden"
  history_days    = 7
  rate_per_minute = 60
  tools           = ["list_locations", "get_current_weather", "get_weather_forecast", "get_weather_alerts"]
}

output "assistant_token" {
  value     = tl_cirrus_mcp_client.assistant.token
  sensitive = true
}`}},
			Notes: []schema.Note{{Kind: "warning", MD: "The client's `token` is kept in Terraform state, which is how Terraform can hand it to the agent. Protect the state, and raise `token_version` to replace the token."}},
		},
		Identity:  schema.Identity{Attributes: []string{"id"}, ImportIDDescription: "the client's ID or slug"},
		Lifecycle: schema.Lifecycle{Update: true, Import: true},
		Attributes: map[string]*schema.Attribute{
			"id": {Type: schema.TypeString, Computed: true, Stable: true, Description: "The client's ID."},
			"slug": {Type: schema.TypeString, Optional: true, Computed: true, KeepPrior: &schema.KeepPrior{},
				Validators: &schema.Validators{Pattern: slugPattern}, Description: "A unique short name; unset: made from the name when created."},
			"name":        {Type: schema.TypeString, Required: true, Validators: &schema.Validators{MinLength: ptr(int64(1)), MaxLength: ptr(int64(100))}, Description: "A name for people."},
			"description": {Type: schema.TypeString, Optional: true, Validators: &schema.Validators{MaxLength: ptr(int64(1000))}, Description: "What the client is for."},
			"enabled":     {Type: schema.TypeBool, Optional: true, Computed: true, Default: true, Description: "A disabled client's tokens are refused."},
			"tools":       {Type: schema.TypeSet, Element: &schema.TypeSpec{Type: schema.TypeString}, Optional: true, Description: "The tools the client may call, such as get_weather_forecast; include list_locations, which the others refer to. Unset: all."},
			"all_locations": {Type: schema.TypeBool, Optional: true, Computed: true, Default: false,
				Description: "The client sees every saved location, those added later included."},
			"arbitrary_locations": {Type: schema.TypeBool, Optional: true, Computed: true, Default: false,
				Description: "The client may ask about coordinates and places that are not saved locations (Cirrus makes temporary ones)."},
			"coordinates": {Type: schema.TypeString, Optional: true, Computed: true, Default: clients.CoordinatesApproximate,
				Validators:  &schema.Validators{OneOf: []string{clients.CoordinatesExact, clients.CoordinatesApproximate, clients.CoordinatesHidden}, OneOfDocs: coordinatesDocs},
				Description: "How precisely the client learns coordinates: exact, approximate or hidden."},
			"history_days": {Type: schema.TypeInt64, Optional: true, Computed: true, Default: int64(30), Validators: &schema.Validators{Min: ptr(int64(0)), Max: ptr(int64(36600))},
				Description: "How many days of history the client may read; 0: none."},
			"locations": {Type: schema.TypeSet, Element: &schema.TypeSpec{Type: schema.TypeString}, Optional: true,
				Description: "Slugs of the saved locations granted one by one; unset: none (see all_locations)."},
			"rate_per_minute": {Type: schema.TypeInt64, Optional: true, Computed: true, Default: int64(clients.DefaultRate), Validators: &schema.Validators{Min: ptr(int64(0)), Max: ptr(int64(10000))},
				Description: "Tool calls allowed per minute; 0: no limit."},
			"expires_at": {Type: schema.TypeString, Optional: true, Description: "When the client stops working, as RFC 3339 such as 2027-01-01T00:00:00Z; unset: never.", Example: "2027-01-01T00:00:00Z"},
			"token": {Type: schema.TypeString, Computed: true, Sensitive: true, KeepPrior: &schema.KeepPrior{UnlessChanged: []string{"token_version"}},
				Description: "The bearer token Terraform issued for the client, for its MCP connection. Null after an import."},
			"token_version": {Type: schema.TypeInt64, Optional: true, Description: "Raise it to issue a new token and revoke the one Terraform issued before."},
		},
	}
}

type clientState struct {
	ID                 string   `json:"id"`
	Slug               *string  `json:"slug"`
	Name               string   `json:"name"`
	Description        *string  `json:"description"`
	Enabled            bool     `json:"enabled"`
	Tools              []string `json:"tools"`
	AllLocations       bool     `json:"all_locations"`
	ArbitraryLocations bool     `json:"arbitrary_locations"`
	Coordinates        string   `json:"coordinates"`
	HistoryDays        int64    `json:"history_days"`
	Locations          []string `json:"locations"`
	RatePerMinute      int64    `json:"rate_per_minute"`
	ExpiresAt          *string  `json:"expires_at"`
	Token              *string  `json:"token"`
	TokenVersion       *int64   `json:"token_version"`
}

// clientApplied is the private state: the token Terraform issued, revoked
// when it is replaced.
type clientApplied struct {
	TokenID string `json:"token_id,omitempty"`
}

func readClientApplied(raw json.RawMessage) clientApplied {
	var a clientApplied
	_ = json.Unmarshal(raw, &a)
	return a
}

func clientOf(c clients.Client, prior clientState, token *string, idx locationIndex) clientState {
	s := clientState{ID: c.ID, Slug: ptr(c.Slug), Name: c.Name, Description: optStr(c.Description, prior.Description), Enabled: c.Enabled,
		Tools: optionalList(c.Tools, prior.Tools), AllLocations: c.AllLocations, ArbitraryLocations: c.ArbitraryLocations, Coordinates: c.Coordinates,
		HistoryDays: int64(c.HistoryDays), RatePerMinute: int64(c.RatePerMinute), Token: token, TokenVersion: prior.TokenVersion}
	if !c.ExpiresAt.IsZero() {
		s.ExpiresAt = ptr(c.ExpiresAt.UTC().Format(time.RFC3339))
		if prior.ExpiresAt != nil {
			if t, err := time.Parse(time.RFC3339, *prior.ExpiresAt); err == nil && t.UnixMilli() == c.ExpiresAt.UnixMilli() {
				s.ExpiresAt = prior.ExpiresAt
			}
		}
	}
	ids := make([]string, 0, len(c.Locations))
	for _, g := range c.Locations {
		ids = append(ids, g.LocationID)
	}
	s.Locations = optionalList(idx.refs(ids, prior.Locations), prior.Locations)
	return s
}

func clientInput(c clientState, idx locationIndex) (clients.Input, error) {
	if err := noSpaces("name", c.Name); err != nil {
		return clients.Input{}, err
	}
	if _, err := idx.resolveAll("locations", c.Locations); err != nil {
		return clients.Input{}, err
	}
	locs := c.Locations
	if locs == nil {
		locs = []string{}
	}
	in := clients.Input{Name: c.Name, Slug: deref(c.Slug), Description: deref(c.Description), Enabled: ptr(c.Enabled), Tools: c.Tools,
		AllLocations: c.AllLocations, ArbitraryLocations: c.ArbitraryLocations, Coordinates: c.Coordinates, HistoryDays: ptr(int(c.HistoryDays)),
		Locations: &locs, RatePerMinute: ptr(int(c.RatePerMinute))}
	if c.ExpiresAt != nil {
		t, err := time.Parse(time.RFC3339, *c.ExpiresAt)
		if err != nil {
			return in, link.InvalidArgument("/expires_at", "expires_at is not an RFC 3339 time", "Write it as 2027-01-01T00:00:00Z.")
		}
		in.ExpiresAt = t
	}
	return in, nil
}

type clientHandler struct{ *handlers }

func (h *clientHandler) Create(ctx context.Context, req *link.CreateRequest) (*link.CreateResponse, error) {
	if err := h.allow(ctx, identity.ClientsManage); err != nil {
		return nil, err
	}
	var cfg clientState
	if err := req.Planned.Decode(&cfg); err != nil {
		return nil, err
	}
	idx, err := h.locationIndex(ctx)
	if err != nil {
		return nil, h.fail(ctx, "list locations", err, nil)
	}
	in, err := clientInput(cfg, idx)
	if err != nil {
		return nil, err
	}
	created, err := h.s.Clients.Create(ctx, in)
	if err != nil {
		return nil, h.fail(ctx, "create an MCP client", err, clientSchema().Attributes)
	}
	var priv clientApplied
	if len(created.Client.Tokens) == 1 {
		priv.TokenID = created.Client.Tokens[0].ID
	}
	return &link.CreateResponse{State: clientOf(created.Client, cfg, str(created.Token), idx), Private: priv}, nil
}

func (h *clientHandler) Read(ctx context.Context, req *link.ReadRequest) (*link.ReadResponse, error) {
	if err := h.allow(ctx, identity.ClientsRead); err != nil {
		return nil, err
	}
	var prior clientState
	if err := req.Prior.Decode(&prior); err != nil {
		return nil, err
	}
	ref := prior.ID
	if ref == "" {
		ref = deref(prior.Slug)
	}
	c, err := h.s.Clients.Get(ctx, ref)
	if err != nil {
		return nil, h.fail(ctx, "read an MCP client", err, nil)
	}
	idx, err := h.locationIndex(ctx)
	if err != nil {
		return nil, h.fail(ctx, "list locations", err, nil)
	}
	return &link.ReadResponse{State: clientOf(c, prior, prior.Token, idx), Private: readClientApplied(req.Private)}, nil
}

func (h *clientHandler) Update(ctx context.Context, req *link.UpdateRequest) (*link.UpdateResponse, error) {
	if err := h.allow(ctx, identity.ClientsManage); err != nil {
		return nil, err
	}
	var cfg, prior clientState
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
	in, err := clientInput(cfg, idx)
	if err != nil {
		return nil, err
	}
	if in.Slug == "" {
		in.Slug = deref(prior.Slug)
	}
	c, err := h.s.Clients.Update(ctx, prior.ID, in, nil)
	if err != nil {
		return nil, h.fail(ctx, "change an MCP client", err, clientSchema().Attributes)
	}
	priv := readClientApplied(req.Private)
	token := prior.Token
	if deref64(cfg.TokenVersion) != deref64(prior.TokenVersion) {
		raw, tok, err := h.s.Clients.IssueToken(ctx, c.ID, "terraform", 0)
		if err != nil {
			return nil, h.fail(ctx, "issue an MCP client token", err, nil)
		}
		if priv.TokenID != "" {
			if err := h.s.Clients.RevokeToken(ctx, c.ID, priv.TokenID); err != nil && apperr.CodeOf(err) != apperr.CodeNotFound {
				h.s.Log.WarnContext(ctx, "terralink: revoke a replaced MCP client token", "error", err, "client", c.ID)
			}
		}
		token, priv.TokenID = &raw, tok.ID
		if c, err = h.s.Clients.Get(ctx, c.ID); err != nil {
			return nil, h.fail(ctx, "read an MCP client", err, nil)
		}
	}
	return &link.UpdateResponse{State: clientOf(c, cfg, token, idx), Private: priv}, nil
}

func (h *clientHandler) Delete(ctx context.Context, req *link.DeleteRequest) error {
	if err := h.allow(ctx, identity.ClientsManage); err != nil {
		return err
	}
	id, _ := req.Prior.String("id")
	return h.fail(ctx, "remove an MCP client", h.s.Clients.Delete(ctx, id), nil)
}

func (h *clientHandler) Import(ctx context.Context, req *link.ImportRequest) (*link.ImportResponse, error) {
	if err := h.allow(ctx, identity.ClientsRead); err != nil {
		return nil, err
	}
	c, err := h.s.Clients.Get(ctx, req.ID)
	if err != nil {
		return nil, h.fail(ctx, "import an MCP client", err, nil)
	}
	idx, err := h.locationIndex(ctx)
	if err != nil {
		return nil, h.fail(ctx, "list locations", err, nil)
	}
	return &link.ImportResponse{State: clientOf(c, clientState{}, nil, idx)}, nil
}
