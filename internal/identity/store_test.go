package identity_test

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"testing"
	"time"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/auditchain"
	"github.com/aurimasniekis/go-x/auth/password"
	"github.com/aurimasniekis/go-x/auth/rbac"
	"github.com/aurimasniekis/go-x/auth/session"
	"github.com/aurimasniekis/go-x/auth/sqlstore"
	"github.com/aurimasniekis/go-x/auth/token"
	"github.com/aurimasniekis/go-x/auth/webapi"
	"github.com/aurimasniekis/go-x/auth/webapi/webapitest"
	"github.com/aurimasniekis/go-x/sqlitedb"
	"github.com/aurimasniekis/go-x/sqlitedb/sqlitetest"

	"github.com/aurimasniekis/go-cirrus/internal/identity"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/storetest"
)

type seeder struct {
	*identity.Store
	db *store.Store
	t  *testing.T
}

func (s seeder) Add(u webapi.User) {
	err := s.db.DB.Tx(context.Background(), "seed", func(tx *sqlitedb.Tx) error {
		_, err := tx.ExecContext(context.Background(), `INSERT INTO users
			(id, username, display_name, password_hash, totp_secret, totp_enabled, totp_last_step, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 1, 1)`,
			u.ID, u.Username, u.DisplayName, u.PasswordHash, u.TOTPSecret, u.TOTPEnabled, u.TOTPLastStep)
		return err
	})
	if err != nil {
		s.t.Error(err)
	}
}

// The store must keep every promise go-x's sign-in API relies on.
func TestUserStoreContract(t *testing.T) {
	webapitest.Run(t, func(t *testing.T) webapitest.Seeder {
		db := storetest.Open(t)
		return seeder{identity.NewStore(db), db, t}
	})
}

// The store must keep every promise of go-x's identity linking API.
func TestIdentityLinkerContract(t *testing.T) {
	webapitest.RunIdentities(t, func(t *testing.T) webapitest.IdentitySeeder {
		db := storetest.Open(t)
		return seeder{identity.NewStore(db), db, t}
	})
}

// The account writes call the check of their request inside their transaction.
func TestAccountWritesCheckTheirRequest(t *testing.T) {
	webapitest.RunChangeCheck(t, func(t *testing.T) webapitest.Seeder {
		// go-x's contract test holds the write lock for 50 ms on purpose.
		db := storetest.Open(t, sqlitetest.TxMax(time.Second))
		return seeder{identity.NewStore(db), db, t}
	})
}

// The check and the write are one transaction: what the check registers to run
// after its commit sees what was written.
func TestAccountCheckSharesTheWrite(t *testing.T) {
	const id, issuer = "usr_shares", "https://idp.example.com"
	for _, tc := range []struct {
		name  string
		write func(context.Context, seeder) error
		// stored is true once the write is.
		stored string
	}{
		{"password", func(ctx context.Context, s seeder) error {
			_, err := s.ReplacePasswordHash(ctx, id, "old", "new")
			return err
		}, "password_hash = 'new'"},
		{"two-factor", func(ctx context.Context, s seeder) error { return s.BeginTOTP(ctx, id, []byte("secret")) }, "totp_secret IS NOT NULL"},
		{"recovery codes", func(ctx context.Context, s seeder) error {
			return s.ReplaceRecoveryCodes(ctx, id, [][]byte{[]byte("code")})
		},
			"EXISTS (SELECT 1 FROM user_recovery_codes WHERE user_id = users.id)"},
		{"link", func(ctx context.Context, s seeder) error { return s.LinkIdentity(ctx, id, issuer, "new") },
			"EXISTS (SELECT 1 FROM user_identities WHERE user_id = users.id AND subject = 'new')"},
		{"unlink", func(ctx context.Context, s seeder) error { return s.UnlinkIdentity(ctx, id, issuer, "linked") },
			"NOT EXISTS (SELECT 1 FROM user_identities WHERE user_id = users.id AND subject = 'linked')"},
		{"issue token", func(ctx context.Context, s seeder) error {
			return identity.NewTokens(s.Store).Insert(ctx, token.Record[webapi.TokenScope]{ID: "tok_new", OwnerID: id, Name: "new"}, []byte("new"))
		}, "EXISTS (SELECT 1 FROM auth_api_tokens WHERE owner_id = users.id AND id = 'tok_new')"},
		{"revoke token", func(ctx context.Context, s seeder) error {
			return identity.NewTokens(s.Store).Revoke(ctx, "tok_held", time.Now())
		}, "EXISTS (SELECT 1 FROM auth_api_tokens WHERE owner_id = users.id AND id = 'tok_held' AND revoked_at <> 0)"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := storetest.Open(t)
			s := seeder{identity.NewStore(db), db, t}
			s.Add(webapi.User{ID: id, Username: "shares", PasswordHash: "old"})
			if err := s.LinkIdentity(t.Context(), id, issuer, "linked"); err != nil {
				t.Fatal(err)
			}
			held := token.Record[webapi.TokenScope]{ID: "tok_held", OwnerID: id, Name: "held"}
			if err := identity.NewTokens(s.Store).Insert(t.Context(), held, []byte("held")); err != nil {
				t.Fatal(err)
			}
			stored := func(ctx context.Context) (ok bool) {
				if err := db.Read().QueryRowContext(ctx, "SELECT "+tc.stored+" FROM users WHERE id = ?", id).Scan(&ok); err != nil {
					t.Error(err)
				}
				return ok
			}
			seen := false
			var refuse error
			ctx := webapi.ContextWithChangeCheck(t.Context(), func(ctx context.Context, q session.Querier, _ webapi.User) error {
				tx, ok := q.(*sqlitedb.Tx)
				if !ok {
					return fmt.Errorf("the check got %T, not the transaction of the write", q)
				}
				tx.AfterCommit(func() { seen = stored(context.WithoutCancel(ctx)) })
				return refuse
			})
			refuse = webapi.ErrAccountChanged
			if err := tc.write(ctx, s); !errors.Is(err, webapi.ErrAccountChanged) || stored(t.Context()) {
				t.Errorf("a refused change: stored %v, error %v", stored(t.Context()), err)
			}
			refuse = nil
			if err := tc.write(ctx, s); err != nil {
				t.Fatal(err)
			}
			if !seen {
				t.Error("the transaction the check got committed without the write")
			}
		})
	}
}

// The roles in force follow the stored ones also when the request that changed
// them has ended by the time of the commit.
func TestRolesLoadOutlivesCaller(t *testing.T) {
	f, ctx := newFixture(t), store.System(t.Context(), "test")
	eve, err := f.users.Create(ctx, identity.UserInput{Username: "eve", Roles: []rbac.Role{identity.RoleManager}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.users.Create(ctx, identity.UserInput{Username: "root", Roles: []rbac.Role{identity.RoleAdmin}}); err != nil {
		t.Fatal(err)
	}
	reqCtx, hangUp := context.WithCancel(ctx)
	defer hangUp()
	// Runs in the transaction: the commit itself is not stopped by it.
	confirmed := store.Require(store.WithConfirm(reqCtx, func(_ context.Context, tx *sqlitedb.Tx, _ []rbac.Permission) error {
		tx.AfterCommit(hangUp)
		return nil
	}))
	if _, err := f.users.Update(confirmed, eve.ID, identity.UserInput{Username: "eve", Roles: []rbac.Role{identity.RoleViewer}}, anyVersion); err != nil {
		t.Fatal(err)
	}
	if reqCtx.Err() == nil || f.engine.Allowed(eve.ID, identity.Domain, identity.RulesManage) {
		t.Error("the former roles are in force")
	}
}

type fixture struct {
	users  *identity.Users
	store  *identity.Store
	engine *rbac.Engine
	tokens *token.Manager[webapi.TokenScope]
	log    *auditchain.Store
}

func newFixture(t *testing.T) fixture {
	t.Helper()
	db := storetest.Open(t)
	st := identity.NewStore(db)
	engine, err := rbac.New(t.Context(), identity.Policy(), st)
	if err != nil {
		t.Fatal(err)
	}
	hasher, err := password.New(password.WithParams(password.OWASPMinimumParams()))
	if err != nil {
		t.Fatal(err)
	}
	sessions, err := session.NewManager(sqlstore.Sessions(db.DB))
	if err != nil {
		t.Fatal(err)
	}
	tokens, err := token.NewManager[webapi.TokenScope](token.MustFormat("cirrus", "at"), identity.NewTokens(st))
	if err != nil {
		t.Fatal(err)
	}
	return fixture{identity.NewUsers(st, hasher, sessions, tokens, engine), st, engine, tokens, db.Chain}
}

const goodPassword = "a long enough password"

func anyVersion(identity.User) error { return nil }

func TestLastAdministratorIsKept(t *testing.T) {
	f, ctx := newFixture(t), store.System(t.Context(), "test")
	admin, err := f.users.Create(ctx, identity.UserInput{Username: " Admin ", Roles: []rbac.Role{identity.RoleAdmin}, Password: goodPassword})
	if err != nil {
		t.Fatal(err)
	}
	if admin.Username != "admin" || !f.engine.Allowed(admin.ID, identity.Domain, identity.UsersManage) {
		t.Fatalf("unexpected administrator: %+v", admin)
	}
	for name, change := range map[string]func() error{
		"delete": func() error { return f.users.Delete(ctx, admin.ID) },
		"disable": func() error {
			_, err := f.users.Update(ctx, admin.ID, identity.UserInput{Username: "admin", Roles: admin.Roles, Disabled: true}, anyVersion)
			return err
		},
		"demote": func() error {
			_, err := f.users.Update(ctx, admin.ID, identity.UserInput{Username: "admin", Roles: []rbac.Role{identity.RoleViewer}}, anyVersion)
			return err
		},
	} {
		if err := change(); !errors.Is(err, apperr.ErrConflict) {
			t.Errorf("%s: got %v, want a conflict", name, err)
		}
	}
	if u, err := f.users.Get(ctx, admin.ID); err != nil || u.Disabled || len(u.Roles) != 1 || u.Roles[0] != identity.RoleAdmin {
		t.Fatalf("a refused change was applied: %+v, %v", u, err)
	}
}

func TestDisabledUserLosesAccess(t *testing.T) {
	f, ctx := newFixture(t), store.System(t.Context(), "test")
	for _, in := range []identity.UserInput{
		{Username: "root", Roles: []rbac.Role{identity.RoleAdmin}, Password: goodPassword},
		{Username: "eve", Roles: []rbac.Role{identity.RoleManager}, Password: goodPassword},
	} {
		if _, err := f.users.Create(ctx, in); err != nil {
			t.Fatal(err)
		}
	}
	eve, err := f.store.UserByUsername(ctx, "eve")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.users.Update(ctx, eve.ID, identity.UserInput{Username: "eve", Roles: []rbac.Role{identity.RoleManager}, Disabled: true}, anyVersion); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.UserByID(ctx, eve.ID); !errors.Is(err, webapi.ErrNotFound) {
		t.Errorf("a disabled user can still sign in: %v", err)
	}
	if f.engine.Allowed(eve.ID, identity.Domain, identity.WeatherRead) {
		t.Error("a disabled user keeps permissions")
	}
	events, err := f.log.Query(ctx, auditchain.Filter{TargetID: eve.ID, Newest: true})
	if err != nil || len(events) != 2 || events[0].Event.Action != "user.update" {
		t.Errorf("audit log: %+v, %v", events, err)
	}
}

func TestRolesOnlyGrow(t *testing.T) {
	f, ctx := newFixture(t), store.System(t.Context(), "test")
	ids := map[rbac.Role]string{}
	for _, r := range identity.Policy().Order {
		u, err := f.users.Create(ctx, identity.UserInput{Username: string(r), Roles: []rbac.Role{r}})
		if err != nil {
			t.Fatal(err)
		}
		ids[r] = u.ID
	}
	order := identity.Policy().Order
	for i, r := range order[:len(order)-1] {
		for _, p := range f.engine.RolePermissions(r) {
			if !f.engine.Allowed(ids[order[i+1]], identity.Domain, p) {
				t.Errorf("%s may %s but %s may not", r, p, order[i+1])
			}
		}
	}
	if f.engine.Allowed(ids[identity.RoleManager], identity.Domain, identity.UsersManage) {
		t.Error("a manager may manage users")
	}
	if f.engine.Allowed(ids[identity.RoleViewer], identity.Domain, identity.LocationsManage) {
		t.Error("a viewer may review proposals")
	}
}

func TestDeletedUserLosesTokens(t *testing.T) {
	f, ctx := newFixture(t), store.System(t.Context(), "test")
	var ids []string
	for _, name := range []string{"root", "other"} {
		u, err := f.users.Create(ctx, identity.UserInput{Username: name, Roles: []rbac.Role{identity.RoleAdmin}})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, u.ID)
	}
	raw, _, err := f.tokens.Issue(ctx, token.IssueInput[webapi.TokenScope]{OwnerID: ids[1], Name: "ci"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.users.Delete(ctx, ids[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.tokens.Authenticate(ctx, raw, netip.Addr{}); err == nil {
		t.Error("the token of a deleted user still works")
	}
}

// An unknown user holds no identity, so unlinking one is a no-op, as the
// IdentityLinker contract says.
func TestUnlinkIdentityOfUnknownUser(t *testing.T) {
	st := identity.NewStore(storetest.Open(t))
	if err := st.UnlinkIdentity(t.Context(), "no-such-user", "https://idp.example.com", "sub"); err != nil {
		t.Fatalf("unlink for an unknown user: %v", err)
	}
}
