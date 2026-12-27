package settings_test

import (
	"context"
	"testing"

	"github.com/aurimasniekis/go-x/audit"
	"github.com/aurimasniekis/go-x/humakit"

	"github.com/aurimasniekis/go-cirrus/internal/settings"
	"github.com/aurimasniekis/go-cirrus/internal/store"
	"github.com/aurimasniekis/go-cirrus/internal/storetest"
)

// TestGeneralSavesInARow follows what the settings page does: read the
// section, save it with the tag of that read, then save again with the tag
// the save answered with.
func TestGeneralSavesInARow(t *testing.T) {
	st := storetest.Open(t)
	ctx := store.Unconfirmed(store.WithActor(context.Background(), audit.Actor{Kind: audit.KindUser, ID: "u", Name: "u"}))
	cur, err := settings.Get[settings.General](ctx, st.Read())
	if err != nil {
		t.Fatal(err)
	}
	tag := humakit.ETag(cur)
	for _, contact := range []string{"alice@example.com", "bob@example.com", ""} {
		cur.Contact = contact
		saved, err := settings.Put(ctx, st, cur, func(stored settings.General) error { return humakit.IfMatch(tag, humakit.ETag(stored)) })
		if err != nil {
			t.Fatalf("save with contact %q: %v", contact, err)
		}
		tag = humakit.ETag(saved)
		again, _ := settings.Get[settings.General](ctx, st.Read())
		if humakit.ETag(again) != tag {
			t.Fatalf("the tag the save answered with differs from the next read")
		}
		cur = saved
	}
}
