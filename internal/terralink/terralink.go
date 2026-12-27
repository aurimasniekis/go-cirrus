// Package terralink is Cirrus's TerraLink Link: Terraform manages locations,
// provider instances, weather rules, MCP clients, webhooks and settings
// through the same services as the API, with the caller's API token and
// permissions, and the same audit log.
//
// Removing a location through Terraform only removes it (as the web app's
// Remove does): its collected weather history stays, and creating a location
// with the same slug again brings it back with that history. Deleting the
// history for good is left to a person in the web app.
package terralink

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/auth/rbac"
	"github.com/aurimasniekis/go-x/auth/webapi"

	"github.com/aurimasniekis/terraform-provider-terralink/sdk/gateway"
	"github.com/aurimasniekis/terraform-provider-terralink/sdk/link"
	"github.com/aurimasniekis/terraform-provider-terralink/sdk/protocol"
	"github.com/aurimasniekis/terraform-provider-terralink/sdk/schema"

	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/clients"
	"github.com/aurimasniekis/go-cirrus/internal/identity"
	"github.com/aurimasniekis/go-cirrus/internal/publish"
	"github.com/aurimasniekis/go-cirrus/internal/rules"
	"github.com/aurimasniekis/go-cirrus/internal/store"
)

// Prefix is where the gateway is served.
const Prefix = "/terralink"

// Discovery is where the gateway describes the Links it serves.
const Discovery = protocol.WellKnownPath

// Version is the contract's version. Any change to the definitions,
// including their documentation, is a new contract: raise it then.
const Version = "1.0.0"

// Hooks run after a change, as the API's do.
type Hooks struct {
	// Locations runs after a location or provider changed (wakes the
	// collector).
	Locations func()
	// General runs after the general settings changed (the operator
	// contact is in the User-Agent sent to providers).
	General func()
	// Collection runs after the collection settings changed.
	Collection func()
	// Pulse runs after the Pulse settings changed.
	Pulse func()
	// Network runs after the network settings changed.
	Network func()
}

// Services are what the Link's handlers call.
type Services struct {
	Store    *store.Store
	Catalog  *catalog.Catalog
	Rules    *rules.Service
	Clients  *clients.Service
	Webhooks *publish.Webhooks
	Hooks    Hooks
	Log      *slog.Logger
	// Allow checks the caller's permission; nil: the signed-in principal's,
	// who also needs terralink:manage.
	Allow func(ctx context.Context, perm rbac.Permission) error
}

// New defines and freezes the Link.
func New(s Services) (*link.Frozen, error) {
	if s.Log == nil {
		s.Log = slog.New(slog.DiscardHandler)
	}
	l := link.New(link.Info{
		ID:      "cirrus",
		Name:    "Cirrus",
		Version: Version,
		Summary: "Manages Cirrus's weather locations, providers, rules, MCP clients, webhooks and settings.",
		DescriptionMD: "Cirrus collects weather for saved locations from several providers, keeps its history, evaluates rules on it, " +
			"publishes events to Pulse and webhooks, and lets AI agents read it through MCP. This Link manages what the web app's " +
			"Locations, Providers, Rules, MCP Clients, Webhooks and Settings pages manage, with the same checks, permissions and " +
			"audit log. Destroying a location keeps its weather history: only a person deletes history, in the web app.",
		AuthNotesMD: "Create an API token in Cirrus under Settings → API Tokens and send it as " +
			"`Authorization: Bearer <token>` in the provider block's `headers`. The token needs `terralink:manage`, and the " +
			"permission of what it changes: locations `locations:manage`, providers `providers:manage`, rules `rules:manage`, " +
			"MCP clients `clients:manage`, webhooks and the Pulse settings `publishing:manage`, other settings `settings:manage`. " +
			"Refreshing needs the matching read permission: `weather:read` for locations and providers (and `locations:manage` " +
			"for the exact coordinates of private locations), `rules:read`, `clients:read`, `publishing:read` and `settings:read`.",
	})
	h := &handlers{s: s}
	for _, r := range []struct {
		name string
		def  schema.Resource
		impl resource
	}{
		{"location", locationSchema(), &locationHandler{h}},
		{"provider", providerSchema(), &providerHandler{h}},
		{"rule", ruleSchema(), &ruleHandler{h}},
		{"mcp_client", clientSchema(), &clientHandler{h}},
		{"webhook", webhookSchema(), &webhookHandler{h}},
		{"settings", settingsSchema(), &settingsHandler{h}},
	} {
		if err := l.Resource(r.name, r.def, r.impl); err != nil {
			return nil, err
		}
	}
	for _, d := range []struct {
		name string
		def  schema.DataSource
		impl link.DataSourceHandler
	}{
		{"locations", locationsSchema(), &locationsSource{h}},
		{"providers", providersSchema(), &providersSource{h}},
		{"provider_types", providerTypesSchema(), &providerTypesSource{h}},
	} {
		if err := l.DataSource(d.name, d.def, d.impl); err != nil {
			return nil, err
		}
	}
	return l.Freeze()
}

// public says whether a request is for discovery or the schema, which
// describe the API, hold no data, and Terraform fetches before it has a token.
func public(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	p := r.URL.Path
	return p == Discovery || strings.HasPrefix(p, Prefix+"/v1/links/") && (strings.HasSuffix(p, "/schema") || strings.Contains(p, "/schemas/"))
}

// Handler serves the gateway under Prefix and its discovery document. Put it
// behind Cirrus's authentication: discovery and the schema are open, and
// everything else needs a signed-in caller, whose permissions each operation
// checks.
func Handler(frozen *link.Frozen, log *slog.Logger) (http.Handler, error) {
	g, err := gateway.New([]*link.Frozen{frozen}, gateway.WithLogger(log))
	if err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !public(r) {
			if _, ok := webapi.PrincipalFrom(r.Context()); !ok {
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("WWW-Authenticate", "Bearer")
				w.WriteHeader(http.StatusUnauthorized)
				_ = json.NewEncoder(w).Encode(protocol.ErrorResponse{Diagnostics: []protocol.Diagnostic{{
					Severity: "error", Code: protocol.CodeUnauthenticated,
					Summary: "Send a Cirrus API token",
					Detail:  "Create one with terralink:manage under Settings → API Tokens and put Authorization = \"Bearer <token>\" in the provider's headers.",
				}}})
				return
			}
		}
		g.ServeHTTP(w, r)
	}), nil
}

type resource interface {
	link.ResourceHandler
	link.Importer
}

type handlers struct{ s Services }

// allow checks the caller's permission. Handlers go on with the context it
// returns, in which every change asks for the permission again when it is
// stored.
func (h *handlers) allow(ctx context.Context, perm rbac.Permission) (context.Context, error) {
	check := allow
	if h.s.Allow != nil {
		check = h.s.Allow
	}
	if err := check(ctx, perm); err != nil {
		return ctx, err
	}
	return store.Require(ctx, identity.Terralink, perm), nil
}

// allow checks the permission of the signed-in principal, who must also hold
// terralink:manage: a token made for scripts does not manage configuration
// through Terraform unless it was given that.
func allow(ctx context.Context, perm rbac.Permission) error {
	p, ok := webapi.PrincipalFrom(ctx)
	switch {
	case !ok:
		return link.Errorf(protocol.CodeUnauthenticated, "send a Cirrus API token as Authorization: Bearer <token>")
	case p.Limited:
		return link.Errorf(protocol.CodeUnauthenticated, "the session's second factor is missing")
	case !p.Can(identity.Terralink):
		return link.Errorf(protocol.CodePermissionDenied, "the API token lacks the permission %s", identity.Terralink)
	case !p.Can(perm):
		return link.Errorf(protocol.CodePermissionDenied, "the API token lacks the permission %s", perm)
	}
	return nil
}

// fail turns a service error into the protocol's: field errors point at the
// attribute they concern, and unexpected errors are logged, not shown.
func (h *handlers) fail(ctx context.Context, what string, err error, attrs map[string]*schema.Attribute) error {
	if err == nil {
		return nil
	}
	var le *link.Error
	if errors.As(err, &le) {
		return err
	}
	var ae *apperr.Error
	if !errors.As(err, &ae) {
		h.s.Log.ErrorContext(ctx, "terralink: "+what, "error", err)
		return err
	}
	switch ae.Code {
	case apperr.CodeNotFound:
		return link.NotFound("%s", ae.Message)
	case apperr.CodeAlreadyExists, apperr.CodeConflict, apperr.CodePrecondition:
		return link.Conflict("%s", ae.Message)
	case apperr.CodeForbidden:
		return link.Errorf(protocol.CodePermissionDenied, "%s", ae.Message)
	case apperr.CodeUnauthenticated:
		return link.Errorf(protocol.CodeUnauthenticated, "%s", ae.Message)
	case apperr.CodeInvalid:
		if len(ae.Fields) > 0 {
			f := ae.Fields[0]
			var more []string
			for _, o := range ae.Fields[1:] {
				more = append(more, o.Field+": "+o.Message)
			}
			return link.InvalidArgument(path(f.Field, attrs), f.Field+": "+f.Message, strings.Join(more, "\n"))
		}
		return link.InvalidArgument("", ae.Message, "")
	}
	h.s.Log.ErrorContext(ctx, "terralink: "+what, "error", err)
	return err
}

// path is the attribute a service's field name concerns, such as
// /config for config.endpoint, or none when the Link has no such
// attribute.
func path(field string, attrs map[string]*schema.Attribute) string {
	top := field
	if i := strings.IndexAny(top, ".["); i >= 0 {
		top = top[:i]
	}
	if _, ok := attrs[top]; ok {
		return "/" + top
	}
	return ""
}

// decodeStrict reads JSON into v, refusing unknown keys, for JSON attributes.
func decodeStrict(raw string, v any) error {
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if d.More() {
		return errors.New("text after the JSON value")
	}
	return nil
}

// canonical is a value's JSON with sorted keys and no spacing, to compare.
func canonical(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	var any any
	if json.Unmarshal(b, &any) != nil {
		return string(b)
	}
	out, _ := json.Marshal(any) // maps marshal with sorted keys
	return string(out)
}

// str is an optional string attribute: null for an empty value.
func str(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func deref64(v *int64) int64 {
	if v == nil {
		return 0
	}
	return *v
}

func ptr[T any](v T) *T { return &v }

// optionalList is an optional collection attribute: null while the
// configuration has none and the server has none either.
func optionalList[T any](server []T, prior []T) []T {
	if len(server) == 0 && prior == nil {
		return nil
	}
	if server == nil {
		return []T{}
	}
	return server
}

// configDecoder is the configuration of a request, for write-only values.
type configDecoder interface{ Decode(any) error }

// optStr is an optional string in the prior's form: "" stays "" when it was
// configured so, else empty is null.
func optStr(server string, prior *string) *string {
	if prior != nil && *prior == server {
		return prior
	}
	return str(server)
}

// run calls a hook when it is set.
func run(hook func()) {
	if hook != nil {
		hook()
	}
}

// noSpaces refuses a value Cirrus would store trimmed: Terraform needs back
// exactly what it sent.
func noSpaces(attr, v string) error {
	if strings.TrimSpace(v) != v {
		return link.InvalidArgument("/"+attr, attr+" starts or ends with spaces", "Cirrus would store it without them.")
	}
	return nil
}

// locationIndex finds locations by ID, slug or former slug (alias),
// removed ones included.
type locationIndex map[string]catalog.Location

func (h *handlers) locationIndex(ctx context.Context) (locationIndex, error) {
	all, err := h.s.Catalog.Locations(ctx, catalog.LocationFilter{IncludeRemoved: true})
	if err != nil {
		return nil, err
	}
	idx := locationIndex{}
	// Slugs win over aliases and IDs over both, should one equal another.
	for _, l := range all {
		for _, a := range l.Aliases {
			idx[a] = l
		}
	}
	for _, l := range all {
		idx[l.Slug] = l
	}
	for _, l := range all {
		idx[l.ID] = l
	}
	return idx, nil
}

// resolve finds the active location a configuration names.
func (idx locationIndex) resolve(ref string) (catalog.Location, bool) {
	l, ok := idx[ref]
	return l, ok && l.RemovedAt == nil
}

// refs names locations as the configuration did (by slug, former slug or
// ID) while that still names the same location, else by slug. names are how
// the service gives them: slugs or IDs.
func (idx locationIndex) refs(names, prior []string) []string {
	out := make([]string, 0, len(names))
	for _, n := range names {
		l, ok := idx[n]
		ref := n
		if ok {
			ref = l.Slug
			for _, p := range prior {
				if pl, found := idx[p]; found && pl.ID == l.ID {
					ref = p
					break
				}
			}
		}
		out = append(out, ref)
	}
	return out
}

// resolveAll resolves the configured location names, refusing unknown ones
// and two names of one location, and returns them as configured.
func (idx locationIndex) resolveAll(attr string, refs []string) ([]catalog.Location, error) {
	seen := map[string]string{}
	out := make([]catalog.Location, 0, len(refs))
	for _, ref := range refs {
		l, ok := idx.resolve(ref)
		if !ok {
			return nil, link.InvalidArgument("/"+attr, "no location "+ref,
				"Name saved locations by their slug; the tl_cirrus_locations data source lists them.")
		}
		if other, dup := seen[l.ID]; dup {
			return nil, link.InvalidArgument("/"+attr, ref+" and "+other+" are the same location", "Name each location once.")
		}
		seen[l.ID] = ref
		out = append(out, l)
	}
	return out, nil
}
