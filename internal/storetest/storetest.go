// Package storetest opens migrated databases for tests.
package storetest

import (
	"context"
	"log/slog"
	"testing"

	"github.com/aurimasniekis/go-x/keyring"
	"github.com/aurimasniekis/go-x/sqlitedb"
	"github.com/aurimasniekis/go-x/sqlitedb/sqlitetest"
	"github.com/nats-io/jwt/v2"
	"github.com/nats-io/nkeys"

	"github.com/aurimasniekis/go-cirrus/internal/store"
)

//nolint:gochecknoglobals // one key for all test databases, so the template's keys open
var kek = keyring.GenerateKEK()

func wrapper() keyring.KeyWrapper {
	w, err := keyring.NewLocalWrapper(kek)
	if err != nil {
		panic(err)
	}
	return w
}

//nolint:gochecknoglobals // migrations run once per test binary
var template = sqlitetest.NewTemplate(func(ctx context.Context, db *sqlitedb.DB) error {
	_, err := store.New(ctx, db, wrapper(), slog.New(slog.DiscardHandler))
	return err
})

// Open returns an empty, migrated store that is closed with the test. The
// options set the database's limits, as in sqlitetest.
func Open(tb testing.TB, opts ...sqlitetest.Option) *store.Store {
	tb.Helper()
	s, err := store.New(tb.Context(), template.Open(tb, opts...), wrapper(), slog.New(slog.DiscardHandler))
	if err != nil {
		tb.Fatal(err)
	}
	return s
}

// PulseCreds mints a NATS .creds file shaped like one Pulse issues (a user
// JWT tagged with its client ID, signed by a throwaway account), for tests
// that enable publishing. No server accepts it.
func PulseCreds(tb testing.TB) string {
	tb.Helper()
	account, err := nkeys.CreateAccount()
	if err != nil {
		tb.Fatal(err)
	}
	user, err := nkeys.CreateUser()
	if err != nil {
		tb.Fatal(err)
	}
	pub, _ := user.PublicKey()
	claims := jwt.NewUserClaims(pub)
	claims.Name = "cirrus-test"
	claims.Tags.Add("pulse-client:cli_test")
	token, err := claims.Encode(account)
	if err != nil {
		tb.Fatal(err)
	}
	seed, _ := user.Seed()
	creds, err := jwt.FormatUserConfig(token, seed)
	if err != nil {
		tb.Fatal(err)
	}
	return string(creds)
}
