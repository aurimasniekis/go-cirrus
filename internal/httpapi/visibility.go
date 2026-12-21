package httpapi

import (
	"context"

	"github.com/aurimasniekis/go-x/auth/rbac"

	"github.com/aurimasniekis/go-cirrus/internal/identity"
)

// visibility says which permission shows that a resource of a kind changed.
//
//nolint:gochecknoglobals // read-only definitions
var visibility = map[string]rbac.Permission{
	"user":            identity.UsersManage,
	"settings":        identity.SettingsRead,
	"provider":        identity.WeatherRead,
	"location":        identity.WeatherRead,
	"backfill":        identity.WeatherRead,
	"weather":         identity.WeatherRead, // new data of a location
	"job":             identity.WeatherRead,
	"weather_alert":   identity.WeatherRead,
	"rule":            identity.RulesRead,
	"rule_state":      identity.RulesRead,
	"mcp_client":      identity.ClientsRead,
	"webhook":         identity.PublishingRead,
	"published_event": identity.PublishingRead,
}

// MaySee reports whether the caller may learn that a resource of this kind
// changed. An unknown kind is visible to nobody.
func MaySee(ctx context.Context, kind string) bool {
	perm, ok := visibility[kind]
	return ok && Can(perm).Check(ctx) == nil
}
