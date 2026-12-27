package store_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/audit"
	"github.com/aurimasniekis/go-x/auditchain"
	"github.com/aurimasniekis/go-x/auth/rbac"
	"github.com/aurimasniekis/go-x/sqlitedb"

	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/storetest"
)

func allow(context.Context, *sqlitedb.Tx, []rbac.Permission) error { return nil }

// A write says whose it is. A context that names neither a caller nor Cirrus
// writes nothing.
func TestTxNeedsToKnowWhoWrites(t *testing.T) {
	st := storetest.Open(t)
	bg := context.Background()
	for _, tc := range []struct {
		name    string
		ctx     context.Context
		allowed bool
	}{
		{"fresh", bg, false},
		{"actor only", store.WithActor(bg, audit.Actor{Kind: "system", ID: "x"}), false},
		{"permissions only", store.Require(bg), false},
		{"caller nothing was required of", store.WithConfirm(bg, allow), false},
		{"system for a caller", store.System(store.WithConfirm(bg, allow), "test"), false},
		{"caller", store.Require(store.WithConfirm(bg, allow)), true},
		{"system", store.System(bg, "test"), true},
		{"unconfirmed", store.Unconfirmed(bg), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ran := false
			err := st.Tx(tc.ctx, "test.write", func(*sqlitedb.Tx) error {
				ran = true
				return nil
			})
			if ran != tc.allowed || (err == nil) != tc.allowed {
				t.Fatalf("wrote %v, error %v", ran, err)
			}
			if store.Denied(err) {
				t.Errorf("a mistake of the program is answered as the caller's: %v", err)
			}
		})
	}
}

// The caller is asked for everything that was required, in the transaction of
// the write, and a denied change is recorded once. An error of the write
// itself is not a denial, whatever its code.
func TestTxConfirmsCaller(t *testing.T) {
	st := storetest.Open(t)
	a, b := rbac.Permission{Object: "a", Action: "read"}, rbac.Permission{Object: "b", Action: "manage"}
	own := apperr.New(apperr.CodeForbidden, "not this one")
	for _, tc := range []struct {
		name            string
		confirm, write  error
		want            error
		outcome, reason string
	}{
		{name: "allowed"},
		{"access ended", store.ErrAccessEnded, nil, store.ErrAccessEnded, "denied", "access_ended"},
		{"permission removed", store.ErrNotAllowed, nil, store.ErrNotAllowed, "denied", "permission_removed"},
		{name: "the write fails", write: own, want: own},
	} {
		t.Run(tc.name, func(t *testing.T) {
			action := "test." + strings.ReplaceAll(tc.name, " ", "_")
			var need []rbac.Permission
			ctx := store.WithConfirm(t.Context(), func(ctx context.Context, tx *sqlitedb.Tx, n []rbac.Permission) error {
				need = n
				if _, err := tx.ExecContext(ctx, "SELECT 1"); err != nil {
					t.Error(err)
				}
				return tc.confirm
			})
			ran := false
			err := st.Tx(store.Require(store.Require(ctx, a), b), action, func(*sqlitedb.Tx) error {
				ran = true
				return tc.write
			})
			if !errors.Is(err, tc.want) || ran != (tc.confirm == nil) {
				t.Errorf("wrote %v, error %v", ran, err)
			}
			if len(need) != 2 || need[0] != a || need[1] != b {
				t.Errorf("asked for %v", need)
			}
			events, err := st.Chain.Query(t.Context(), auditchain.Filter{Action: action})
			if err != nil {
				t.Fatal(err)
			}
			if tc.outcome == "" {
				if len(events) != 0 {
					t.Errorf("recorded %+v", events)
				}
				return
			}
			if len(events) != 1 || string(events[0].Event.Outcome) != tc.outcome || events[0].Event.Reason != tc.reason || events[0].Event.Target.Kind != "test" {
				t.Errorf("recorded %+v", events)
			}
		})
	}
}
