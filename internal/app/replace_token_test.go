package app_test

import (
	"testing"

	"github.com/aurimasniekis/go-cirrus/internal/store"
)

// Replacing a token revokes only a working token of the same client: any other
// ID leaves nothing to revoke, and the audit log names no revocation.
func TestReplaceTokenRevokesOnlyOwnWorkingToken(t *testing.T) {
	s := openSite(t)
	admin := s.signIn("admin")
	ctx := store.System(t.Context(), "test")
	client := func(name string) (id, token, tokenID string) {
		t.Helper()
		var made struct{ Token string }
		admin.want(201, "POST", "/api/v1/mcp-clients", obj{"name": name}, &made)
		c, err := s.a.Clients.Get(ctx, name)
		if err != nil || len(c.Tokens) != 1 {
			t.Fatalf("client %s: %+v, %v", name, c.Tokens, err)
		}
		return c.ID, made.Token, c.Tokens[0].ID
	}
	mine, _, _ := client("mine")
	_, theirs, theirsID := client("theirs")
	_, revoked, err := s.a.Clients.IssueToken(ctx, mine, "revoked", 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.a.Clients.RevokeToken(ctx, mine, revoked.ID); err != nil {
		t.Fatal(err)
	}
	revocations := len(admin.events("mcp_client.revoke_token", ""))

	for name, old := range map[string]string{
		"another client's": theirsID,
		"unknown":          "no-such-token",
		"already revoked":  revoked.ID,
	} {
		if _, _, err := s.a.Clients.ReplaceToken(ctx, mine, "replacement", old); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := len(admin.events("mcp_client.revoke_token", "")); got != revocations {
			t.Errorf("%s: %d revocations recorded, were %d", name, got, revocations)
			revocations = got
		}
	}
	if got := mcpWorks(t, s, theirs); got != 200 {
		t.Errorf("the other client's token answers %d", got)
	}
}
