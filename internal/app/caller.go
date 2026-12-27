package app

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/aurimasniekis/go-x/auth/rbac"
	"github.com/aurimasniekis/go-x/auth/session"
	"github.com/aurimasniekis/go-x/auth/sqlstore"
	"github.com/aurimasniekis/go-x/auth/token"
	"github.com/aurimasniekis/go-x/auth/webapi"
	"github.com/aurimasniekis/go-x/sqlitedb"

	"github.com/aurimasniekis/go-cirrus/internal/identity"
	"github.com/aurimasniekis/go-cirrus/internal/store"
)

// confirming gives an authenticated request the way to confirm its caller
// again, which every change it asks for does in its transaction.
func (a *App) confirming(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p, ok := webapi.PrincipalFrom(r.Context()); ok {
			r = r.WithContext(store.WithConfirm(r.Context(), a.confirm(r, p)))
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) confirm(r *http.Request, p webapi.Principal) store.Confirm {
	cookie, _ := a.cookie.Value(r)
	return func(ctx context.Context, tx *sqlitedb.Tx, need []rbac.Permission) error {
		var scope []rbac.Permission
		if p.FromToken() {
			t, err := sqlstore.Tokens[webapi.TokenScope](a.Store.DB).GetTx(ctx, tx, p.TokenID)
			if errors.Is(err, token.ErrNotFound) || err == nil && (t.Revoked() || t.Expired(time.Now())) {
				return store.ErrAccessEnded
			}
			if err != nil {
				return err
			}
			scope = t.Scope.Permissions
		} else {
			s, err := a.sessions.ValidateTx(ctx, tx, cookie)
			if errors.Is(err, session.ErrUnauthorized) || err == nil && (s.ID != p.SessionID || s.Limited) {
				return store.ErrAccessEnded
			}
			if err != nil {
				return err
			}
		}
		roles, enabled, err := identity.RolesTx(ctx, tx, p.UserID)
		if err != nil {
			return err
		}
		if !enabled {
			return store.ErrAccessEnded
		}
		// From the roles as stored: those in force for requests follow only
		// after the commit of a change.
		var perms []rbac.Permission
		for _, role := range roles {
			perms = append(perms, a.engine.RolePermissions(role)...)
		}
		if p.FromToken() {
			perms = rbac.Cap(perms, scope)
		}
		if !rbac.Covers(perms, need) {
			return store.ErrNotAllowed
		}
		return nil
	}
}
