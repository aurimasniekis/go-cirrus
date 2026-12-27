package app

import (
	"context"
	"net/http"

	"github.com/aurimasniekis/go-x/auth/rbac"
	"github.com/aurimasniekis/go-x/auth/session"
	"github.com/aurimasniekis/go-x/auth/webapi"

	"github.com/aurimasniekis/go-cirrus/internal/identity"
)

// WrapUsers puts wrap between the sign-in API and the user store.
func WrapUsers(o *Options, wrap func(*identity.Store) webapi.UserStore) { o.wrapUsers = wrap }

// OnlyAuthenticate signs a request in and nothing more.
func OnlyAuthenticate(a *App) func(http.Handler) http.Handler { return a.auth.Authenticate() }

// Authenticate signs a request in as the server does.
func Authenticate(a *App) func(http.Handler) http.Handler { return a.authenticate }

// Sessions is the server's session manager.
func Sessions(a *App) *session.Manager { return a.sessions }

// ChangeStream serves the change stream as the server does, and gives seen the
// context of each request.
func ChangeStream(a *App, seen func(context.Context)) http.Handler {
	changes := a.changes()
	return a.authenticate(a.auth.EndWithSession(webapi.WithRecheck(a.recheck))(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			seen(r.Context())
			changes.ServeHTTP(w, r)
		})))
}

// FailTokenScope makes the look up of what a token is limited to fail.
func FailTokenScope(a *App, err error) {
	a.tokenScope = func(context.Context, string) ([]rbac.Permission, error) { return nil, err }
}
