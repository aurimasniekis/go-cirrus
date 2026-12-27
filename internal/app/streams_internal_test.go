package app

import (
	"context"
	"errors"
	"testing"

	"github.com/aurimasniekis/go-x/auth/rbac"
	"github.com/aurimasniekis/go-x/changefeed"

	"github.com/aurimasniekis/go-cirrus/internal/identity"
)

func testListener() *listener {
	perm := identity.UsersManage
	return &listener{
		userID: "u",
		readRoles: func(_ context.Context, id string) ([]rbac.Role, error) {
			if id == "u" {
				return []rbac.Role{"none", "r"}, nil
			}
			return nil, nil
		},
		means: func(r rbac.Role) []rbac.Permission {
			if r == "r" {
				return []rbac.Permission{perm}
			}
			return nil
		},
		end: func(error) {},
	}
}

// Whatever is missing about a stream's caller, it hears nothing.
func TestListenerNeedsEverything(t *testing.T) {
	perm := identity.UsersManage
	for name, c := range map[string]struct {
		change func(*listener)
		kind   string
		want   bool
	}{
		"session":             {func(*listener) {}, "user", true},
		"token":               {func(l *listener) { l.fromToken, l.scope = true, []rbac.Permission{perm} }, "user", true},
		"token without scope": {func(l *listener) { l.fromToken = true }, "user", false},
		"nobody":              {func(l *listener) { l.userID = "" }, "user", false},
		"another user":        {func(l *listener) { l.userID = "v" }, "user", false},
		"unknown type":        {func(*listener) {}, "secret", false},
	} {
		l := testListener()
		c.change(l)
		if got := l.mayHear(t.Context(), changefeed.Change{Seq: 1, Type: c.kind, ID: "x"}); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// Roles are read at the first change, at one of the caller's own account and
// after a jump in the numbers, not for every change.
func TestListenerReadsRolesSeldom(t *testing.T) {
	l := testListener()
	reads, read := 0, l.readRoles
	l.readRoles = func(ctx context.Context, id string) ([]rbac.Role, error) {
		reads++
		return read(ctx, id)
	}
	seq := int64(0)
	hear := func(kind, id string) {
		seq++
		l.mayHear(t.Context(), changefeed.Change{Seq: seq, Type: kind, ID: id})
	}
	for range 1000 {
		hear("user", "v")
		hear("unknown", "u")
	}
	if reads != 1 {
		t.Errorf("%d reads for changes that say nothing about the caller, want 1", reads)
	}
	hear("user", "u")
	if reads != 2 {
		t.Errorf("%d reads after a change of the caller's account, want 2", reads)
	}
	seq++ // removed by the cleanup
	hear("user", "v")
	hear("user", "v")
	if reads != 3 {
		t.Errorf("%d reads after a jump, want 3", reads)
	}
}

// One failed read ends the stream for good: what comes after the undecided
// change is not sent, though the roles could be read again.
func TestListenerEndsWhenRolesAreUnknown(t *testing.T) {
	l := testListener()
	broken, read := false, l.readRoles
	l.readRoles = func(ctx context.Context, id string) ([]rbac.Role, error) {
		if broken {
			broken = false
			return nil, errors.New("broken")
		}
		return read(ctx, id)
	}
	ended := 0
	l.end = func(error) { ended++ }
	if !l.mayHear(t.Context(), changefeed.Change{Seq: 1, Type: "user", ID: "v"}) || ended != 0 {
		t.Fatal("the first change was not heard")
	}
	broken = true
	for seq, id := range []string{"u", "v", "u"} {
		if l.mayHear(t.Context(), changefeed.Change{Seq: int64(seq + 2), Type: "user", ID: id}) {
			t.Errorf("heard change %d", seq+2)
		}
	}
	if ended != 1 {
		t.Errorf("ended %d times", ended)
	}
}
