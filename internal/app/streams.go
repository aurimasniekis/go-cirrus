package app

import (
	"context"
	"net/http"
	"slices"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/auth/rbac"
	"github.com/aurimasniekis/go-x/auth/webapi"
	"github.com/aurimasniekis/go-x/changefeed"
	"github.com/aurimasniekis/go-x/httpserver"

	"github.com/aurimasniekis/go-cirrus/internal/httpapi"
)

// listener decides what one change stream tells its caller. The stream asks it
// about every change, in order and from one goroutine.
//
// It remembers the caller's roles. Whatever changes them records a change of
// the caller's own account in the same transaction, so roles read once are good
// until the stream reaches such an entry.
type listener struct {
	userID    string
	fromToken bool
	scope     []rbac.Permission // of the token; it never changes
	// readRoles returns what the caller holds as it is stored now.
	readRoles func(ctx context.Context, userID string) ([]rbac.Role, error)
	// means returns what a role may do.
	means func(rbac.Role) []rbac.Permission
	// end ends the stream because of an error.
	end func(error)

	roles []rbac.Role
	last  int64 // the change roles are good for; 0: none were read
	ended bool
}

// mayHear reports whether the caller may be told of c. ctx is the stream's: once
// the stream has ended, nothing more is sent of a batch already read. When the
// roles cannot be read it ends the stream and says no to everything after: a
// later change that was sent would make the client resume behind the one left
// undecided.
func (l *listener) mayHear(ctx context.Context, c changefeed.Change) bool {
	if l.ended || ctx.Err() != nil {
		return false
	}
	// Numbers follow each other without a gap, also across a rollback. Only the
	// cleanup of old entries makes one, and may have removed the caller's.
	if l.last == 0 || c.Seq != l.last+1 || c.Type == "user" && c.ID == l.userID {
		roles, err := l.readRoles(ctx, l.userID)
		if err != nil {
			l.ended = true
			l.end(err)
			return false
		}
		l.roles = roles
	}
	l.last = c.Seq
	perm, known := httpapi.ShownBy(c.Type)
	if !known {
		return false
	}
	want := []rbac.Permission{perm}
	return slices.ContainsFunc(l.roles, func(r rbac.Role) bool { return rbac.Covers(l.means(r), want) }) &&
		(!l.fromToken || rbac.Covers(l.scope, want))
}

// changes serves the change stream. A client whose stream ended reconnects and
// resumes after the last change it was sent.
func (a *App) changes() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, _ := webapi.PrincipalFrom(r.Context()) // nobody holds no role
		// The server's shutdown would otherwise wait for the stream.
		ctx, cancel := httpserver.StreamContext(r.Context())
		defer cancel()
		l := &listener{
			userID: p.UserID, fromToken: p.FromToken(), readRoles: a.Users.RolesNow, means: a.engine.RolePermissions,
			end: func(err error) {
				if ctx.Err() == nil {
					a.log.ErrorContext(ctx, "cannot read the roles of a change stream's caller: the stream ends", "error", err)
				}
				cancel()
			},
		}
		if l.fromToken {
			var err error
			if l.scope, err = a.tokenScope(ctx, p.TokenID); err != nil {
				_ = apperr.WriteProblem(w, r, err)
				return
			}
		}
		changefeed.Handler(a.Store.Read(), a.Store.Changes, changefeed.WithFilter(l.mayHear)).ServeHTTP(w, r.WithContext(ctx))
	})
}
