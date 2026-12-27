package store

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/audit"
	"github.com/aurimasniekis/go-x/auth/rbac"
	"github.com/aurimasniekis/go-x/auth/webapi"
	"github.com/aurimasniekis/go-x/sqlitedb"
)

// The answers to a change whose caller may not make it any more.
var (
	ErrAccessEnded = apperr.New(apperr.CodeUnauthenticated, "your session or token is no longer valid")
	ErrNotAllowed  = apperr.New(apperr.CodeForbidden, "you no longer have the permission for this")
)

// Confirm checks, inside the transaction of a write, that the caller of a
// request may make it: the session or token is valid, the account or MCP
// client is enabled, and it holds every permission in need. It answers
// ErrAccessEnded, ErrNotAllowed or the error that kept it from telling, and
// writes nothing.
type Confirm func(ctx context.Context, tx *sqlitedb.Tx, need []rbac.Permission) error

type (
	systemKey      struct{}
	confirmKey     struct{}
	requireKey     struct{}
	unconfirmedKey struct{}
)

// WithConfirm returns ctx with the way to confirm its caller. Whatever
// authenticates a request adds it.
func WithConfirm(ctx context.Context, c Confirm) context.Context {
	return context.WithValue(ctx, confirmKey{}, c)
}

// Require returns ctx with the permissions its caller's changes need, on top
// of those required before. Without a permission the caller only has to be
// signed in.
func Require(ctx context.Context, perms ...rbac.Permission) context.Context {
	have, _ := ctx.Value(requireKey{}).([]rbac.Permission)
	return context.WithValue(ctx, requireKey{}, append(append([]rbac.Permission{}, have...), perms...))
}

// System returns ctx for Cirrus's own work, with Cirrus as the audit actor.
func System(ctx context.Context, name string) context.Context {
	return context.WithValue(WithActor(ctx, audit.Actor{Kind: "system", ID: name, Name: name}), systemKey{}, true)
}

// Unconfirmed returns ctx for a write that is not a change the caller asks
// for: what Cirrus records about a request, what follows from a change
// already stored, or a write with a check of its own. It lets Tx write with
// or without a caller.
func Unconfirmed(ctx context.Context) context.Context {
	return context.WithValue(ctx, unconfirmedKey{}, true)
}

// Tx is the write transaction of the database. The context has to say whose
// write it is:
//
//   - a request's caller. Tx first confirms them, so a change is stored only
//     while its caller may make it. A caller it cannot confirm, or one that
//     nothing was required of, writes nothing.
//   - Cirrus's own work, marked with System or Unconfirmed. It is the plain
//     transaction.
//
// Any other context is an error of the program.
//
// The embedded DB.Tx and Write ask nothing. They are for start-up and for
// libraries that write in the background.
//
// name is the audit action of a change that is denied.
func (s *Store) Tx(ctx context.Context, name string, fn func(*sqlitedb.Tx) error) error {
	check, err := confirmation(ctx, name)
	if err != nil {
		return err
	}
	if check == nil {
		return s.DB.Tx(ctx, name, fn)
	}
	var denied error
	err = s.DB.Tx(ctx, name, func(tx *sqlitedb.Tx) error {
		if denied = check(ctx, tx); denied != nil {
			return denied
		}
		return fn(tx)
	})
	if denied != nil {
		s.recordDenied(ctx, name, denied)
	}
	return err
}

// Exec is Tx for a single statement. It returns how many rows it changed.
func (s *Store) Exec(ctx context.Context, name, query string, args ...any) (n int64, err error) {
	err = s.Tx(ctx, name, func(tx *sqlitedb.Tx) error {
		res, err := tx.ExecContext(ctx, query, args...)
		if err != nil {
			return err
		}
		n, err = res.RowsAffected()
		return err
	})
	return n, err
}

// confirmation is the question Tx asks before it writes, or nil for Cirrus's
// own work.
func confirmation(ctx context.Context, name string) (func(context.Context, *sqlitedb.Tx) error, error) {
	if skip, _ := ctx.Value(unconfirmedKey{}).(bool); skip {
		return nil, nil
	}
	confirm, _ := ctx.Value(confirmKey{}).(Confirm)
	if _, signedIn := webapi.PrincipalFrom(ctx); !signedIn && confirm == nil {
		// System does not stand in for a caller: a request that has one is
		// confirmed whoever is named as the actor.
		if system, _ := ctx.Value(systemKey{}).(bool); system {
			return nil, nil
		}
		return nil, fmt.Errorf("store: %s: the context does not say who writes: pass on the context of the operation (httpapi.Add, "+
			"agentapi's add) or the one a TerraLink handler's allow returns, or mark Cirrus's own work with store.System or store.Unconfirmed", name)
	}
	need, required := ctx.Value(requireKey{}).([]rbac.Permission)
	if confirm == nil || !required {
		return nil, fmt.Errorf("store: %s: no way to tell whether the caller may make this change: declare the operation with httpapi.Add "+
			"and a rule, or go on with the context a TerraLink handler's allow returns; where nobody is to be confirmed, use store.Unconfirmed", name)
	}
	return func(ctx context.Context, tx *sqlitedb.Tx) error { return confirm(ctx, tx, need) }, nil
}

// Denied reports whether err matches any error that answers 401 or 403, such
// as Tx's answer to a caller who may not make a change.
func Denied(err error) bool { return errors.Is(err, ErrAccessEnded) || errors.Is(err, ErrNotAllowed) }

// recordDenied writes the audit event of a change that stored nothing because
// its caller may not make it, after its transaction was rolled back.
func (s *Store) recordDenied(ctx context.Context, action string, err error) {
	var reason string
	switch {
	case errors.Is(err, ErrAccessEnded):
		reason = "access_ended"
	case errors.Is(err, ErrNotAllowed):
		reason = "permission_removed"
	default:
		return // the check itself failed
	}
	kind, _, _ := strings.Cut(action, ".")
	// The answer stands when it cannot be recorded; the recorder logs that.
	_ = s.Audit.Record(context.WithoutCancel(ctx), audit.Event{Action: action, Outcome: audit.OutcomeDenied, Reason: reason, Target: audit.Target{Kind: kind}})
}
