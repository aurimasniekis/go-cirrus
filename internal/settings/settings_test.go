package settings_test

import (
	"context"
	"testing"

	"github.com/aurimasniekis/go-x/apperr"
	"github.com/aurimasniekis/go-x/audit"

	"github.com/aurimasniekis/go-cirrus/internal/settings"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/storetest"
)

// TestPulseNeedsCredentials: Pulse takes no connection without a .creds
// file, so publishing cannot be enabled without one, nor the stored one
// removed while it stays enabled.
func TestPulseNeedsCredentials(t *testing.T) {
	st := storetest.Open(t)
	ctx := store.Unconfirmed(store.WithActor(context.Background(), audit.Actor{Kind: audit.KindUser, ID: "u", Name: "u"}))
	p := settings.Default[settings.Pulse]()
	p.Enabled = true
	if _, err := settings.Put(ctx, st, p, nil); apperr.CodeOf(err) != apperr.CodeInvalid {
		t.Fatalf("enabled without credentials: %v", err)
	}
	p.Credentials = storetest.PulseCreds(t)
	if _, err := settings.Put(ctx, st, p, nil); err != nil {
		t.Fatal(err)
	}
	// Saving again without the write-only field keeps the stored file.
	p.Credentials = ""
	got, err := settings.Put(ctx, st, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	if cur, _ := settings.Get[settings.Pulse](ctx, st.Read()); !cur.Enabled || !cur.HasCredentials || got.Credentials != "" {
		t.Fatalf("kept %+v", cur)
	}
	p.ClearCredentials = true
	if _, err := settings.Put(ctx, st, p, nil); apperr.CodeOf(err) != apperr.CodeInvalid {
		t.Fatalf("removed credentials while enabled: %v", err)
	}
	p.Enabled = false
	if _, err := settings.Put(ctx, st, p, nil); err != nil {
		t.Fatalf("disabling and removing: %v", err)
	}
}
