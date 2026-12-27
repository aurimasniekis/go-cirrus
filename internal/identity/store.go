package identity

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/aurimasniekis/go-x/auth/oidc"
	"github.com/aurimasniekis/go-x/auth/rbac"
	"github.com/aurimasniekis/go-x/auth/webapi"
	"github.com/aurimasniekis/go-x/sqlitedb"
	"github.com/aurimasniekis/go-x/ulid"

	"github.com/aurimasniekis/go-cirrus/internal/store"
)

// Store keeps users in SQLite. It implements webapi.UserStore and
// rbac.GrantLoader. A disabled user is invisible to both, so sessions and API
// tokens of that user stop working at once.
type Store struct {
	db *store.Store
	// JITRole is the role of accounts created by a first SSO sign-in.
	JITRole rbac.Role
}

// NewStore returns the user store kept in db.
func NewStore(db *store.Store) *Store { return &Store{db: db, JITRole: RoleViewer} }

var (
	_ webapi.UserStore      = (*Store)(nil)
	_ webapi.IdentityLinker = (*Store)(nil)
	_ rbac.GrantLoader      = (*Store)(nil)
)

const signInColumns = `id, username, display_name, password_hash, totp_secret, totp_enabled, totp_last_step`

func signIn(ctx context.Context, q querier, where string, args ...any) (webapi.User, error) {
	var u webapi.User
	err := q.QueryRowContext(ctx, `SELECT `+signInColumns+` FROM users WHERE disabled = 0 AND `+where, args...).
		Scan(&u.ID, &u.Username, &u.DisplayName, &u.PasswordHash, &u.TOTPSecret, &u.TOTPEnabled, &u.TOTPLastStep)
	if errors.Is(err, sql.ErrNoRows) {
		return webapi.User{}, fmt.Errorf("%w: user", webapi.ErrNotFound)
	}
	return u, err
}

// UserByUsername implements webapi.UserStore.
func (st *Store) UserByUsername(ctx context.Context, username string) (webapi.User, error) {
	return signIn(ctx, st.db.Read(), "username = ?", username)
}

// UserByID implements webapi.UserStore.
func (st *Store) UserByID(ctx context.Context, id string) (webapi.User, error) {
	return signIn(ctx, st.db.Read(), "id = ?", id)
}

// UserByIdentity implements webapi.UserStore. Identities are matched by issuer
// and subject, never by e-mail address.
func (st *Store) UserByIdentity(ctx context.Context, issuer, subject string) (webapi.User, error) {
	return signIn(ctx, st.db.Read(), "id = (SELECT user_id FROM user_identities WHERE issuer = ? AND subject = ?)", issuer, subject)
}

// The writes of this file belong to signing in and to a user's own account, and
// the sign-in API says who may ask for them. So they are Unconfirmed: the
// confirmation of an operation's caller is not for them.

// CreateFederated implements webapi.UserStore.
func (st *Store) CreateFederated(ctx context.Context, c oidc.Claims) (webapi.User, error) {
	var id string
	err := st.db.Tx(store.Unconfirmed(ctx), "user.create_federated", func(tx *sqlitedb.Tx) error {
		err := tx.QueryRowContext(ctx, `SELECT user_id FROM user_identities WHERE issuer = ? AND subject = ?`, c.Issuer, c.Subject).Scan(&id)
		if !errors.Is(err, sql.ErrNoRows) {
			return err // nil: another first sign-in linked it already
		}
		name := NormalizeUsername(c.PreferredUsername)
		var taken int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM users WHERE username = ?`, name).Scan(&taken); err != nil {
			return err
		}
		if ValidUsername(name) != nil || taken > 0 {
			name = "sso-" + strings.ToLower(ulid.New().String())
		}
		u := User{Username: name, DisplayName: c.Name, Roles: []rbac.Role{st.JITRole}}
		if err := insertUser(ctx, tx, &u, ""); err != nil {
			return err
		}
		id = u.ID
		_, err = tx.ExecContext(ctx, `INSERT INTO user_identities (issuer, subject, user_id, created_at) VALUES (?, ?, ?, ?)`,
			c.Issuer, c.Subject, id, tx.NowMillis())
		return err
	})
	if err != nil {
		return webapi.User{}, err
	}
	return st.UserByID(ctx, id)
}

// LinkIdentity implements webapi.IdentityLinker. The table's primary key makes
// the link of one identity to two users a race that exactly one wins.
func (st *Store) LinkIdentity(ctx context.Context, userID, issuer, subject string) error {
	return st.change(ctx, "user.link_identity", userID, func(tx *sqlitedb.Tx) error {
		var one int
		if err := tx.QueryRowContext(ctx, `SELECT 1 FROM users WHERE id = ? AND disabled = 0`, userID).Scan(&one); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("%w: user", webapi.ErrNotFound)
			}
			return err
		}
		var owner string
		err := tx.QueryRowContext(ctx, `SELECT user_id FROM user_identities WHERE issuer = ? AND subject = ?`, issuer, subject).Scan(&owner)
		switch {
		case err == nil && owner == userID:
			return nil
		case err == nil:
			return webapi.ErrIdentityLinked
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO user_identities (issuer, subject, user_id, created_at) VALUES (?, ?, ?, ?)`,
			issuer, subject, userID, tx.NowMillis())
		return err
	})
}

// UnlinkIdentity implements webapi.IdentityLinker. The check and the removal
// share one write transaction, which SQLite runs one at a time.
func (st *Store) UnlinkIdentity(ctx context.Context, userID, issuer, subject string) error {
	return st.change(ctx, "user.unlink_identity", userID, func(tx *sqlitedb.Tx) error {
		// Check the identity first: a user who holds nothing, an unknown one included, has nothing to remove.
		var one int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM user_identities WHERE user_id = ? AND issuer = ? AND subject = ?`, userID, issuer, subject).Scan(&one)
		if errors.Is(err, sql.ErrNoRows) {
			return nil // not held: nothing to remove
		}
		if err != nil {
			return err
		}
		var held, hash int
		err = tx.QueryRowContext(ctx, `SELECT count(*), (SELECT password_hash <> '' FROM users WHERE id = ?)
			FROM user_identities WHERE user_id = ?`, userID, userID).Scan(&held, &hash)
		if err != nil {
			return err
		}
		if hash == 0 && held < 2 {
			return webapi.ErrLastSignInMethod
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM user_identities WHERE user_id = ? AND issuer = ? AND subject = ?`, userID, issuer, subject)
		return err
	})
}

// Identities implements webapi.IdentityLinker, oldest link first.
func (st *Store) Identities(ctx context.Context, userID string) ([]webapi.Identity, error) {
	rows, err := st.db.Read().QueryContext(ctx, `SELECT issuer, subject, created_at FROM user_identities WHERE user_id = ? ORDER BY created_at, rowid`, userID)
	list, err := store.Collect(rows, err, func(r *sql.Rows) (i webapi.Identity, err error) {
		var at int64
		if err = r.Scan(&i.Issuer, &i.Subject, &at); err == nil {
			i.LinkedAt = time.UnixMilli(at).UTC()
		}
		return i, err
	})
	if list == nil && err == nil {
		list = []webapi.Identity{}
	}
	return list, err
}

func (st *Store) swap(ctx context.Context, name, query string, args ...any) (bool, error) {
	var ok bool
	err := st.db.Tx(store.Unconfirmed(ctx), name, func(tx *sqlitedb.Tx) (err error) {
		ok, err = store.Changed(ctx, tx, query, args...)
		return err
	})
	return ok && err == nil, err
}

// change is the write transaction of a change that a signed-in user may ask
// for. The sign-in API puts a check in such a request's context: it is called
// first, with the account as the transaction reads it, so that the session and
// the account hold when fn writes. Other callers carry no check.
func (st *Store) change(ctx context.Context, name, userID string, fn func(*sqlitedb.Tx) error) error {
	return st.db.Tx(store.Unconfirmed(ctx), name, func(tx *sqlitedb.Tx) error {
		if check, ok := webapi.ChangeCheckFrom(ctx); ok {
			// A missing or disabled account is the zero user.
			now, err := signIn(ctx, tx, "id = ?", userID)
			if err != nil && !errors.Is(err, webapi.ErrNotFound) {
				return err
			}
			if err := check(ctx, tx, now); err != nil {
				return fmt.Errorf("change account: %w", err)
			}
		}
		return fn(tx)
	})
}

// changeIf is change for a single statement; it reports whether it wrote.
func (st *Store) changeIf(ctx context.Context, name, userID, query string, args ...any) (bool, error) {
	var ok bool
	err := st.change(ctx, name, userID, func(tx *sqlitedb.Tx) (err error) {
		ok, err = store.Changed(ctx, tx, query, args...)
		return err
	})
	return ok && err == nil, err
}

// ReplacePasswordHash implements webapi.UserStore.
func (st *Store) ReplacePasswordHash(ctx context.Context, userID, oldHash, newHash string) (bool, error) {
	return st.changeIf(ctx, "user.password", userID, `UPDATE users SET password_hash = ? WHERE id = ? AND password_hash = ?`, newHash, userID, oldHash)
}

// AdvanceTOTPStep implements webapi.UserStore.
func (st *Store) AdvanceTOTPStep(ctx context.Context, userID string, prev, next int64) (bool, error) {
	return st.swap(ctx, "totp.advance", `UPDATE users SET totp_last_step = ? WHERE id = ? AND totp_last_step = ?`, next, userID, prev)
}

// UseRecoveryCode implements webapi.UserStore.
func (st *Store) UseRecoveryCode(ctx context.Context, userID, codeID string, digest []byte) (bool, error) {
	id, err := strconv.ParseInt(codeID, 10, 64)
	if err != nil {
		return false, nil //nolint:nilerr // not an ID of ours, so not a usable code
	}
	return st.swap(ctx, "recovery.use", `UPDATE user_recovery_codes SET used_at = ?
		WHERE id = ? AND user_id = ? AND digest = ? AND used_at = 0`, time.Now().UnixMilli(), id, userID, digest)
}

// BeginTOTP implements webapi.UserStore.
func (st *Store) BeginTOTP(ctx context.Context, userID string, secret []byte) error {
	ok, err := st.changeIf(ctx, "totp.begin", userID, `UPDATE users SET totp_secret = ?, totp_last_step = 0 WHERE id = ? AND totp_enabled = 0`, secret, userID)
	if err != nil || ok {
		return err
	}
	u, err := st.UserByID(ctx, userID)
	if err == nil && u.TOTPEnabled {
		return webapi.ErrTOTPEnabled
	}
	return err
}

// EnableTOTP implements webapi.UserStore.
func (st *Store) EnableTOTP(ctx context.Context, userID string, secret []byte, step int64, recovery [][]byte) (bool, error) {
	var enabled bool
	err := st.change(ctx, "totp.enable", userID, func(tx *sqlitedb.Tx) error {
		ok, err := store.Changed(ctx, tx, `UPDATE users SET totp_enabled = 1, totp_last_step = ?
			WHERE id = ? AND totp_enabled = 0 AND totp_secret = ?`, step, userID, secret)
		if enabled = ok; err != nil || !ok {
			return err
		}
		return replaceCodes(ctx, tx, userID, recovery)
	})
	return enabled && err == nil, err
}

// DisableTOTP implements webapi.UserStore.
func (st *Store) DisableTOTP(ctx context.Context, userID string) error {
	return st.change(ctx, "totp.disable", userID, func(tx *sqlitedb.Tx) error { return disableTOTP(ctx, tx, userID) })
}

func disableTOTP(ctx context.Context, tx *sqlitedb.Tx, userID string) error {
	if _, err := tx.ExecContext(ctx, `UPDATE users SET totp_enabled = 0, totp_secret = NULL, totp_last_step = 0 WHERE id = ?`, userID); err != nil {
		return err
	}
	return replaceCodes(ctx, tx, userID, nil)
}

// UnusedRecoveryCodes implements webapi.UserStore.
func (st *Store) UnusedRecoveryCodes(ctx context.Context, userID string) ([]webapi.RecoveryCode, error) {
	rows, err := st.db.Read().QueryContext(ctx, `SELECT id, digest FROM user_recovery_codes WHERE user_id = ? AND used_at = 0 ORDER BY id`, userID)
	return store.Collect(rows, err, func(r *sql.Rows) (c webapi.RecoveryCode, err error) {
		err = r.Scan(&c.ID, &c.Digest)
		return c, err
	})
}

// ReplaceRecoveryCodes implements webapi.UserStore.
func (st *Store) ReplaceRecoveryCodes(ctx context.Context, userID string, digests [][]byte) error {
	return st.change(ctx, "recovery.replace", userID, func(tx *sqlitedb.Tx) error { return replaceCodes(ctx, tx, userID, digests) })
}

func replaceCodes(ctx context.Context, tx *sqlitedb.Tx, userID string, digests [][]byte) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM user_recovery_codes WHERE user_id = ?`, userID); err != nil {
		return err
	}
	for _, d := range digests {
		if _, err := tx.ExecContext(ctx, `INSERT INTO user_recovery_codes (user_id, digest) VALUES (?, ?)`, userID, d); err != nil {
			return err
		}
	}
	return nil
}

// LoadGrants implements rbac.GrantLoader.
func (st *Store) LoadGrants(ctx context.Context) ([]rbac.Grant, error) {
	rows, err := st.db.Read().QueryContext(ctx, `SELECT r.user_id, r.role FROM user_roles r JOIN users u ON u.id = r.user_id WHERE u.disabled = 0`)
	return store.Collect(rows, err, func(r *sql.Rows) (rbac.Grant, error) {
		g := rbac.Grant{Domain: Domain}
		var role string
		err := r.Scan(&g.Subject, &role)
		g.Role = rbac.Role(role)
		return g, err
	})
}
