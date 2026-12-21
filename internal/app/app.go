// Package app wires the server together.
package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/audit"
	"github.com/aurimasniekis/go-x/auth/oidc"
	"github.com/aurimasniekis/go-x/auth/password"
	"github.com/aurimasniekis/go-x/auth/rbac"
	"github.com/aurimasniekis/go-x/auth/session"
	"github.com/aurimasniekis/go-x/auth/sqlstore"
	"github.com/aurimasniekis/go-x/auth/token"
	"github.com/aurimasniekis/go-x/auth/webapi"
	"github.com/aurimasniekis/go-x/buildinfo"
	"github.com/aurimasniekis/go-x/changefeed"
	"github.com/aurimasniekis/go-x/health"
	"github.com/aurimasniekis/go-x/httpmw"
	"github.com/aurimasniekis/go-x/httpserver"
	"github.com/aurimasniekis/go-x/jobs"
	"github.com/aurimasniekis/go-x/keyring"
	"github.com/aurimasniekis/go-x/metrics"
	"github.com/aurimasniekis/go-x/netpolicy"
	"github.com/aurimasniekis/go-x/outbox"
	"github.com/aurimasniekis/go-x/ratelimit"
	"github.com/aurimasniekis/go-x/sqlitedb"
	"github.com/aurimasniekis/go-x/sse"

	"github.com/aurimasniekis/go-cirrus/internal/alerts"
	"github.com/aurimasniekis/go-cirrus/internal/catalog"
	"github.com/aurimasniekis/go-cirrus/internal/clients"
	"github.com/aurimasniekis/go-cirrus/internal/collector"
	"github.com/aurimasniekis/go-cirrus/internal/config"
	"github.com/aurimasniekis/go-cirrus/internal/fetch"
	"github.com/aurimasniekis/go-cirrus/internal/httpapi"
	"github.com/aurimasniekis/go-cirrus/internal/identity"
	"github.com/aurimasniekis/go-cirrus/internal/provider"
	"github.com/aurimasniekis/go-cirrus/internal/provider/builtin"
	"github.com/aurimasniekis/go-cirrus/internal/publish"
	"github.com/aurimasniekis/go-cirrus/internal/rules"
	"github.com/aurimasniekis/go-cirrus/internal/settings"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/terralink"
	"github.com/aurimasniekis/go-cirrus/internal/weather"
	"github.com/aurimasniekis/go-cirrus/internal/webui"
	"github.com/aurimasniekis/go-cirrus/internal/wxstore"
	"github.com/aurimasniekis/go-cirrus/internal/wxview"
)

const (
	maxBody         = 4 << 20
	minFreeBytes    = 512 << 20
	housekeeping    = time.Hour
	sweepEvery      = 10 * time.Second
	changesKept     = 50_000
	sessionLifetime = 30 * 24 * time.Hour
	sessionIdle     = 7 * 24 * time.Hour
	// temporaryKeptDays is how long a removed temporary location's data
	// stays before it is deleted.
	temporaryKeptDays = 7
)

// App is the wired server.
type App struct {
	Store     *store.Store
	Users     *identity.Users
	Catalog   *catalog.Catalog
	Wx        *wxstore.Store
	View      *wxview.Service
	Collector *collector.Collector
	Alerts    *alerts.Service
	Rules     *rules.Service
	Publisher *publish.Publisher
	Pulse     *publish.Pulse
	Relay     *outbox.Relay
	Webhooks  *publish.Webhooks
	Clients   *clients.Service
	// API gives the OpenAPI document; AgentAPI the agent API's.
	API      huma.API
	AgentAPI huma.API

	cfg      config.Config
	log      *slog.Logger
	sessions *session.Manager
	auth     *webapi.API
	health   *health.Checker
	metrics  *metrics.Metrics
	handler  http.Handler
	// rematch asks the background loop to match warnings to locations
	// again (after a location or provider changed).
	rematch chan struct{}
}

// Options tune New for tests.
type Options struct {
	Info buildinfo.Info
	Log  *slog.Logger
	// PasswordParams replaces the cost of password hashing.
	PasswordParams *password.Params
	// Transport replaces the network providers are reached over (tests).
	Transport http.RoundTripper
	// NoSeed leaves a new installation without providers (tests).
	NoSeed bool
	// OIDCNetPolicy replaces the network policy of single sign-on discovery
	// (tests, which run the identity provider on a loopback address).
	OIDCNetPolicy *netpolicy.Policy
}

// New opens the database and wires every service. Close releases it.
func New(ctx context.Context, cfg config.Config, o Options) (*App, error) {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	kek, err := masterKey(cfg, o.Log)
	if err != nil {
		return nil, err
	}
	st, err := store.Open(ctx, cfg.DatabasePath(), kek, o.Log)
	if err != nil {
		return nil, err
	}
	a := &App{Store: st, cfg: cfg, log: o.Log, rematch: make(chan struct{}, 1)}
	product := "cirrus/" + cmp.Or(o.Info.Version, "dev")
	fc := fetch.New(fetch.Options{UserAgent: collector.UserAgentFor(product, ""), Transport: o.Transport})
	a.Catalog = catalog.New(st, builtin.Registry(), fc, o.Log)
	a.Wx = wxstore.New(st)
	a.View = wxview.New(st, a.Catalog, a.Wx)
	a.Collector = collector.New(st, a.Catalog, a.Wx, o.Log)
	a.Collector.UserAgent = product
	a.Alerts = alerts.New(st, a.Catalog)
	a.Alerts.Log = o.Log
	a.Rules = rules.New(st, a.Catalog, rules.ServiceInputs{View: a.View, Warnings: a.Alerts})
	a.Publisher = publish.NewPublisher(st, o.Log)
	a.Pulse = publish.NewPulse(st, o.Log)
	if a.Relay, err = outbox.NewRelay(st.Write(), a.Pulse, outbox.WithLogger(o.Log), outbox.WithMaxAge(7*24*time.Hour)); err != nil {
		return nil, errors.Join(err, st.Close())
	}
	a.Publisher.SetRelay(a.Relay)
	a.Pulse.SetRelay(a.Relay)
	a.Webhooks = publish.NewWebhooks(st, a.Publisher)

	// Warnings and rules publish in the transaction of their change.
	a.Alerts.Changed = a.Publisher.AlertChanged
	a.Rules.Changed = a.Publisher.RuleChanged
	a.Catalog.Changed = func() { a.Collector.Wake(); a.kickRematch() }
	a.Collector.Hooks = collector.Hooks{
		Collected: a.collected,
		Alerts:    a.Alerts.Ingest,
		Health: func(ctx context.Context, p catalog.Provider, before, after string, cause error) {
			if err := a.Publisher.ProviderHealth(ctx, p, before, after, cause); err != nil {
				a.log.WarnContext(ctx, "publish provider health", "provider", p.Slug, "error", err)
			}
		},
	}
	if a.Clients, err = clients.New(st, a.Catalog); err != nil {
		return nil, errors.Join(err, st.Close())
	}
	if !o.NoSeed {
		if err := a.Catalog.Seed(System(ctx, "seed"), builtin.Seeded()); err != nil {
			return nil, errors.Join(err, st.Close())
		}
	}
	if err := a.wire(ctx, o); err != nil {
		return nil, errors.Join(err, st.Close())
	}
	return a, nil
}

func (a *App) kickRematch() {
	select {
	case a.rematch <- struct{}{}:
	default:
	}
}

// collected follows a successful collection job: the change feed hears of
// new weather, events are published for saved locations, and rules look
// at the new data.
func (a *App) collected(ctx context.Context, r collector.Result) {
	if r.Location == nil || r.Outcome == "unchanged" {
		return
	}
	l := *r.Location
	if err := a.Store.Tx(ctx, "weather.changed", func(tx *sqlitedb.Tx) error {
		return a.Store.Notify(ctx, tx, store.Change{Kind: "weather", Action: "update", ID: l.ID, Name: l.Slug})
	}); err != nil {
		a.log.WarnContext(ctx, "notify weather change", "error", err)
	}
	if l.Kind != catalog.KindSaved {
		return // temporary locations publish nothing and have no rules
	}
	switch r.Capability {
	case provider.HourlyForecast:
		fc, err := a.View.Forecast(ctx, l, wxview.ForecastOptions{Provider: r.Provider.Slug, Hours: 48, Days: 4, Units: weather.CanonicalUnits})
		if err == nil {
			err = a.Publisher.ForecastUpdated(ctx, l, r.Provider, fc)
		}
		if err != nil {
			a.log.WarnContext(ctx, "publish forecast", "location", l.Slug, "error", err)
		}
	case provider.CurrentObservation, provider.CurrentModeled:
		cur, err := a.View.CurrentIn(ctx, l, weather.CanonicalUnits)
		if err == nil {
			err = a.Publisher.CurrentChanged(ctx, l, cur)
		}
		if err != nil {
			a.log.WarnContext(ctx, "publish current conditions", "location", l.Slug, "error", err)
		}
	}
	if err := a.Rules.Evaluate(ctx, l.ID); err != nil {
		a.log.WarnContext(ctx, "evaluate rules", "location", l.Slug, "error", err)
	}
}

// evaluateAll evaluates the rules of every saved location: a rule's
// minimum duration, cooldown and data age pass with time, not only with
// new data.
func (a *App) evaluateAll(ctx context.Context) error {
	locs, err := a.Catalog.Locations(ctx, catalog.LocationFilter{Kind: catalog.KindSaved})
	if err != nil {
		return err
	}
	var errs []error
	for _, l := range locs {
		if err := a.Rules.Evaluate(ctx, l.ID); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", l.Slug, err))
		}
	}
	return errors.Join(errs...)
}

// sweep moves warnings along by time and removes expired temporary
// locations.
func (a *App) sweep(ctx context.Context) error {
	ctx = System(ctx, "sweep")
	_, err := a.Alerts.Sweep(ctx)
	return errors.Join(err, a.Catalog.ExpireTemporary(ctx))
}

func masterKey(cfg config.Config, log *slog.Logger) (keyring.KeyWrapper, error) {
	var key []byte
	var err error
	if cfg.Secrets.MasterKey.IsSet() {
		key, err = keyring.ParseKEK(cfg.Secrets.MasterKey.Value())
	} else {
		path := cfg.MasterKeyPath()
		_, missing := os.Stat(path)
		if key, err = keyring.DevKEKFile(path); err == nil {
			msg := "the master key is kept next to the data it protects; set secrets.master_key to keep it elsewhere"
			if missing != nil {
				msg = "created a master key; back it up, stored secrets cannot be read without it"
			}
			log.Warn(msg, "path", path)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("master key: %w", err)
	}
	return keyring.NewLocalWrapper(key)
}

func (a *App) wire(ctx context.Context, o Options) error {
	var popts []password.Option
	if o.PasswordParams != nil {
		popts = append(popts, password.WithParams(*o.PasswordParams))
	}
	hasher, err := password.New(popts...)
	if err != nil {
		return err
	}
	a.sessions, err = session.NewManager(sqlstore.Sessions(a.Store.DB),
		session.WithNamespace("cirrus"), session.WithHasher(a.Store.Keys.Hasher(store.KeySession)),
		session.WithAbsolute(sessionLifetime), session.WithIdle(sessionIdle),
		session.WithRevocations(session.NewRevocations()))
	if err != nil {
		return err
	}
	tokens, err := token.NewManager[webapi.TokenScope](token.MustFormat("cirrus", "at"), sqlstore.Tokens[webapi.TokenScope](a.Store.DB),
		token.WithHasher(a.Store.Keys.Hasher(store.KeyAPIToken)))
	if err != nil {
		return err
	}
	users := identity.NewStore(a.Store)
	engine, err := rbac.New(ctx, identity.Policy(), users, rbac.WithLogger(a.log))
	if err != nil {
		return err
	}
	a.Users = identity.NewUsers(users, hasher, a.sessions, tokens, engine)
	if err := a.bootstrap(ctx); err != nil {
		return err
	}
	recovery, err := a.Store.Keys.MAC(store.KeyRecovery, []byte("recovery-codes"))
	if err != nil {
		return err
	}
	opts := []webapi.Option{
		webapi.WithPrefix(httpapi.Prefix + "/auth"), webapi.WithIssuer("Cirrus"), webapi.WithLogger(a.log),
		webapi.WithRecorder(a.Store.Audit), webapi.WithSealer(a.Store.Keys.Sealer(store.KeyTOTP)),
		webapi.WithThrottle(ratelimit.NewBackoff(sqlstore.Backoff(a.Store.DB))),
		webapi.WithCookie(session.Cookie{Name: "cirrus_session", Secure: strings.HasPrefix(a.cfg.PublicURL(), "https://"), MaxAge: sessionLifetime}),
		// A failed flow lands on the sign-in page, which hands a signed-in
		// user on to Settings with the error.
		webapi.WithSSOPaths("/", "/sign-in"),
		webapi.WithClientIP(func(r *http.Request) netip.Addr { return httpmw.ClientIPFrom(r.Context()) }),
		// localhost and 127.0.0.1 stand for each other only on a development
		// machine, whose public URL is a loopback one.
		webapi.WithLoopbackAlias(loopbackURL(a.cfg.PublicURL())),
	}
	if oc := a.cfg.OIDC; oc.Issuer != "" {
		oidcOpts := []oidc.Option{oidc.WithLogger(a.log), oidc.WithNamespace("cirrus"), oidc.WithSealer(a.Store.Keys.Sealer(store.KeyTOTP))}
		if o.OIDCNetPolicy != nil {
			oidcOpts = append(oidcOpts, oidc.WithNetPolicy(*o.OIDCNetPolicy))
		}
		client := oidc.NewClient(sqlstore.OIDCStates(a.Store.DB), oidcOpts...)
		opts = append(opts, webapi.WithOIDC(client, webapi.SSOProvider{Label: oc.Label, Provider: oidc.Provider{
			ID: "sso", Issuer: oc.Issuer, ClientID: oc.ClientID, ClientSecret: oc.ClientSecret.Value(), Scopes: oc.Scopes,
			AllowPrivateNetwork: o.OIDCNetPolicy != nil,
		}}))
		if oc.CreateUsers {
			opts = append(opts, webapi.WithJIT(oidc.JITRules{EmailDomains: oc.EmailDomains, Groups: oc.Groups}))
		}
	}
	a.auth, err = webapi.New(webapi.Config{
		PublicURL: a.cfg.PublicURL(), Users: users, Sessions: a.sessions, RBAC: engine, Domain: identity.Domain,
		RecoveryKey: recovery, Hasher: hasher, Tokens: tokens,
	}, opts...)
	if err != nil {
		return err
	}
	a.health = health.New(health.WithLogger(a.log))
	a.health.MustAdd(
		health.Check{Name: "database", Required: true, Func: a.Store.Read().PingContext},
		health.DirWritable("data", a.cfg.Data.Dir),
		health.DiskSpace("disk", a.cfg.Data.Dir, minFreeBytes, 2),
		// Optional: weather works without Pulse; events wait in the outbox.
		health.Check{Name: "pulse", Func: func(ctx context.Context) error {
			if st := a.Pulse.Status(ctx); st.State == publish.PulseError {
				return errors.New(st.State + ": " + st.Error)
			}
			return nil
		}},
	)
	a.metrics, err = metrics.New("cirrus", metrics.WithLogger(a.log))
	if err != nil {
		return err
	}
	if err := a.metrics.RegisterStoreSizes(a.Store.Sizes); err != nil {
		return err
	}
	if err := a.metrics.Register(store.NewCollector(a.Store, a.metrics.Namespace(), a.log)); err != nil {
		return err
	}
	return a.routes(o.Info)
}

// bootstrap creates the first administrator from the configuration.
func (a *App) bootstrap(ctx context.Context) error {
	any, err := a.Users.Any(ctx)
	if err != nil || any {
		return err
	}
	if !a.cfg.Bootstrap.Password.IsSet() {
		a.log.Warn("no user exists; set bootstrap.password or run: cirrus create-admin")
		return nil
	}
	u, err := a.Users.Create(System(ctx, "bootstrap"), identity.UserInput{
		Username: a.cfg.Bootstrap.Username, Roles: []rbac.Role{identity.RoleAdmin}, Password: a.cfg.Bootstrap.Password.Value(),
	})
	if err != nil {
		return fmt.Errorf("create first administrator: %w", err)
	}
	a.log.Info("created the first administrator", "username", u.Username)
	return nil
}

// URL is where browsers reach the server.
func (a *App) URL() string { return a.cfg.PublicURL() }

// Log is the server's logger.
func (a *App) Log() *slog.Logger { return a.log }

// System returns ctx with Cirrus itself as the audit actor.
func System(ctx context.Context, name string) context.Context {
	return store.WithActor(ctx, audit.Actor{Kind: "system", ID: name, Name: name})
}

func (a *App) routes(info buildinfo.Info) error {
	proxies, err := httpmw.ParsePrefixes(a.cfg.HTTP.TrustedProxies...)
	if err != nil {
		return fmt.Errorf("http.trusted_proxies: %w", err)
	}
	ops := &httpapi.Operations{}
	httpapi.AddUsers(ops, a.Users)
	httpapi.AddSettings(ops, a.Store, httpapi.SettingsHooks{General: a.Collector.Wake, Collection: a.Collector.Wake, Pulse: a.Pulse.Reconfigured, Network: a.Collector.Wake})
	wx := httpapi.Weather{Store: a.Store, Catalog: a.Catalog, Collector: a.Collector, View: a.View, Wx: a.Wx, Alerts: a.Alerts, Rules: a.Rules}
	httpapi.AddWeather(ops, wx)
	httpapi.AddPublishing(ops, httpapi.Publishing{Store: a.Store, Catalog: a.Catalog, Pulse: a.Pulse, Webhooks: a.Webhooks, Publisher: a.Publisher})
	httpapi.AddClients(ops, a.Clients)
	httpapi.AddSystem(ops, info, a.health, a.Store.Chain)

	api := http.NewServeMux()
	a.API = ops.Mount(api, info.Version)
	api.Handle("GET "+httpapi.Prefix+"/changes", httpapi.SignedIn().Guard(changefeed.Handler(a.Store.Read(), a.Store.Changes,
		changefeed.WithFilter(func(ctx context.Context, c changefeed.Change) bool { return httpapi.MaySee(ctx, c.Type) }),
		changefeed.WithGuard(a.streamGuard))))
	api.Handle("GET "+httpapi.ExportPath, httpapi.Export(wx))

	authed := a.authenticate(api)

	link, err := terralink.New(terralink.Services{
		Store: a.Store, Catalog: a.Catalog, Rules: a.Rules, Clients: a.Clients, Webhooks: a.Webhooks, Log: a.log,
		Hooks: terralink.Hooks{Locations: a.Collector.Wake, General: a.Collector.Wake, Collection: a.Collector.Wake, Pulse: a.Pulse.Reconfigured, Network: a.Collector.Wake},
	})
	if err != nil {
		return err
	}
	linkH, err := terralink.Handler(link, a.log)
	if err != nil {
		return err
	}
	// Terraform sends a token and no cookies: without one the Link answers
	// in its own protocol, not with the browser's sign-in checks.
	bearer := a.auth.Bearer()(withActor(linkH))
	linkOpen := linkH
	linkH = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" {
			linkOpen.ServeHTTP(w, r)
			return
		}
		bearer.ServeHTTP(w, r)
	})

	ui, err := webui.Handler("/api", terralink.Prefix, "/.well-known", "/mcp", "/agent")
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle(a.auth.Prefix()+"/", a.auth.Handler())
	mux.Handle(httpapi.Prefix+"/", authed)
	mux.Handle(terralink.Prefix+"/", linkH)
	mux.Handle("GET "+terralink.Discovery, linkH)
	mux.Handle("GET /healthz", a.health.Liveness())
	mux.Handle("GET /readyz", a.health.Readiness())
	mux.Handle("GET /metrics", a.authenticate(httpapi.Can(identity.SettingsRead).Guard(a.metrics.Handler())))
	if err := a.mountAgents(mux, info.Version); err != nil {
		return err
	}
	mux.Handle("/", ui)

	a.handler = httpmw.Chain(
		httpmw.RequestID(httpmw.RequestIDConfig{}),
		httpmw.Resolver{Trusted: proxies}.Middleware,
		httpmw.AccessLog(httpmw.AccessLogConfig{Logger: a.log}),
		a.metrics.HTTPMiddleware,
		httpmw.Recover(a.log, nil),
		httpmw.SecurityHeaders(httpmw.SecurityConfig{CSP: func(*http.Request, string) string { return "" }}), // the UI sends its own
		httpmw.NoStore("/api"),
		httpmw.WriteProgress(),
		limitBody,
		a.auditMeta,
	)(mux)
	return nil
}

// limitBody caps request bodies.
func limitBody(next http.Handler) http.Handler { return httpmw.LimitBody(maxBody, nil)(next) }

// authenticate uses the API token when one is sent and the session otherwise,
// and makes the caller the audit actor.
func (a *App) authenticate(next http.Handler) http.Handler {
	next = withActor(next)
	browser, bearer := a.auth.Browser()(next), a.auth.Bearer()(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			bearer.ServeHTTP(w, r)
			return
		}
		browser.ServeHTTP(w, r)
	})
}

func withActor(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := webapi.PrincipalFrom(r.Context()); ok {
			actor := audit.Actor{Kind: audit.KindUser, ID: p.UserID, Name: p.Username}
			if p.FromToken() {
				actor.Via = "token " + p.TokenID
			}
			r = r.WithContext(store.WithActor(r.Context(), actor))
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) auditMeta(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(audit.WithMeta(r.Context(), audit.Meta{
			RequestID: httpmw.RequestIDFrom(r.Context()), IP: httpmw.ClientIPFrom(r.Context()), UserAgent: r.UserAgent(), Via: "http",
		})))
	})
}

// streamGuard ends a stream when its session does or the server stops.
func (a *App) streamGuard(r *http.Request) sse.Guard {
	s, ok := session.FromContext(r.Context())
	if !ok { // an API token: checked again when the client reconnects
		return sse.Guard{}
	}
	w := a.sessions.Watch(s)
	context.AfterFunc(r.Context(), w.Close)
	return sse.Guard{Signal: w.C, Every: time.Minute, Check: func(ctx context.Context) error {
		list, err := a.sessions.List(ctx, s.UserID)
		if err != nil {
			return err
		}
		for _, cur := range list {
			if cur.ID == s.ID {
				return nil
			}
		}
		return sse.ErrUnauthenticated
	}}
}

// Handler is the whole HTTP application.
func (a *App) Handler() http.Handler { return a.handler }

// Run serves until ctx ends, then drains.
func (a *App) Run(ctx context.Context) error {
	cfg := httpserver.Config{Addr: a.cfg.HTTP.Listen, Logger: a.log}
	if a.cfg.HTTP.TLSCert != "" {
		cert, err := httpserver.NewCertReloader(a.cfg.HTTP.TLSCert, a.cfg.HTTP.TLSKey, httpserver.WithCertLogger(a.log))
		if err != nil {
			return err
		}
		cfg.TLS = cert.TLSConfig()
	}
	group := &httpserver.Group{Logger: a.log}
	group.Add("api", httpserver.New(a.handler, cfg))
	if err := group.Listen(ctx); err != nil {
		return err
	}
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	go func() { _ = jobs.Periodic(ctx, "housekeeping", housekeeping, a.housekeeping) }()
	go func() { _ = jobs.Periodic(ctx, "retention", 10*time.Minute, a.Retain) }()
	go func() { _ = jobs.Periodic(ctx, "sweep", time.Minute, a.sweep) }()
	go func() { _ = jobs.Periodic(ctx, "rules", time.Minute, a.evaluateAll) }()
	go func() { _ = a.Relay.Run(ctx) }()
	go a.Webhooks.Run(ctx)
	go a.Collector.Run(ctx)
	go a.rematchLoop(ctx)
	// Locations bound by an earlier release lack the NUTS and FIPS warning
	// areas; bind them again once and match the warnings in force.
	go func() { a.Catalog.Rebind(System(ctx, "rebind")); a.kickRematch() }()
	a.health.MarkReady()
	a.log.Info("cirrus is ready", "url", a.cfg.PublicURL(), "listen", group.Addr("api").String())
	context.AfterFunc(ctx, a.health.MarkStopping)
	return group.Run(ctx)
}

func (a *App) housekeeping(ctx context.Context) error {
	_, err := sqlstore.Purge(ctx, a.Store.DB, time.Now(), sqlstore.PurgeOptions{})
	latest, lerr := changefeed.Latest(ctx, a.Store.Read())
	if lerr == nil && latest > changesKept {
		_, lerr = changefeed.Prune(ctx, a.Store.Write(), latest-changesKept)
	}
	return errors.Join(err, lerr)
}

// rematchLoop matches stored warnings to locations again after a
// location or provider changed.
func (a *App) rematchLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.rematch:
			if err := a.Alerts.Rematch(System(ctx, "alerts")); err != nil && ctx.Err() == nil {
				a.log.Warn("match warnings to locations", "error", err)
			}
		}
	}
}

// Retain removes what retention says is due (every 10 minutes). Removed
// locations keep their history until RemovedDays pass; then the location
// and its history are deleted.
func (a *App) Retain(ctx context.Context) error {
	ctx = System(ctx, "retention")
	keep, err := settings.Get[settings.Retention](ctx, a.Store.Read())
	if err != nil {
		return err
	}
	now := time.Now()
	days := func(n int) int64 { return now.AddDate(0, 0, -n).UnixMilli() }
	date := func(n int) string { return now.UTC().AddDate(0, 0, -n).Format(time.DateOnly) }
	var errs []error
	exec := func(cond bool, q string, args ...any) {
		if cond {
			if _, err := a.Store.Write().ExecContext(ctx, q, args...); err != nil {
				errs = append(errs, err)
			}
		}
	}
	exec(keep.ObservationsDays > 0, `DELETE FROM observations WHERE observed_at < ?`, days(keep.ObservationsDays))
	exec(keep.ObservationsDays > 0, `DELETE FROM daily_summaries WHERE date < ?`, date(keep.ObservationsDays))
	exec(keep.ObservationsDays > 0, `DELETE FROM sensor_readings WHERE measured_at < ?`, days(keep.ObservationsDays))
	exec(keep.SnapshotsDays > 0, `DELETE FROM forecast_snapshots WHERE retrieved_at < ?`, days(keep.SnapshotsDays))
	exec(keep.AirQualityDays > 0, `DELETE FROM air_quality WHERE valid_at < ?`, days(keep.AirQualityDays))
	exec(keep.AlertsDays > 0, `DELETE FROM weather_alerts WHERE status NOT IN ('upcoming', 'active') AND updated_at < ?`, days(keep.AlertsDays))
	exec(keep.RuleHistoryDays > 0, `DELETE FROM weather_rule_history WHERE at < ?`, days(keep.RuleHistoryDays))
	exec(keep.AttemptsDays > 0, `DELETE FROM collection_attempts WHERE started_at < ?`, days(keep.AttemptsDays))
	exec(keep.DeliveriesDays > 0, `DELETE FROM webhook_deliveries WHERE status IN ('succeeded', 'dead') AND created_at < ?`, days(keep.DeliveriesDays))
	exec(keep.DeliveriesDays > 0, `DELETE FROM published_events WHERE created_at < ?`, days(keep.DeliveriesDays))
	exec(keep.RequestsDays > 0, `DELETE FROM mcp_requests WHERE at < ?`, days(keep.RequestsDays))
	if keep.DeliveriesDays > 0 {
		if _, err := a.Relay.Purge(ctx, time.Duration(keep.DeliveriesDays)*24*time.Hour); err != nil {
			errs = append(errs, err)
		}
	}
	if keep.AuditDays > 0 {
		// A prefix cut of the chain: what remains still verifies.
		if _, err := a.Store.Chain.Prune(ctx, now.AddDate(0, 0, -keep.AuditDays)); err != nil {
			errs = append(errs, err)
		}
	}
	// A temporary location (made for an MCP client's question) is purged a
	// week after it expired; a saved one when RemovedDays says so.
	locs, err := a.Catalog.Locations(ctx, catalog.LocationFilter{IncludeRemoved: true})
	if err != nil {
		errs = append(errs, err)
	}
	for _, l := range locs {
		if l.RemovedAt == nil {
			continue
		}
		after := keep.RemovedDays
		if l.Kind == catalog.KindTemporary {
			after = temporaryKeptDays
		}
		if after > 0 && l.RemovedAt.Before(now.AddDate(0, 0, -after)) {
			if err := a.Catalog.PurgeLocation(ctx, l.ID); err != nil {
				errs = append(errs, fmt.Errorf("purge %s: %w", l.Slug, err))
			}
		}
	}
	return errors.Join(errs...)
}

// Close releases the database.
func (a *App) Close() error {
	a.Pulse.Close()
	return a.Store.Close()
}

// ErrNoTerminal is returned when a password is needed but cannot be asked for.
var ErrNoTerminal = apperr.New(apperr.CodeInvalid, "no password given")

// loopbackURL reports whether u's host is localhost or a loopback address.
func loopbackURL(u string) bool {
	p, err := url.Parse(u)
	if err != nil {
		return false
	}
	if h := p.Hostname(); h == "localhost" {
		return true
	} else if ip, err := netip.ParseAddr(h); err == nil {
		return ip.IsLoopback()
	}
	return false
}
