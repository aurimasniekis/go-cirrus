package app

import (
	"net/http"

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
