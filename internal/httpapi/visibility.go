package httpapi

import (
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

// ShownBy returns the permission it takes to learn that a resource of this
// kind changed. An unknown kind is visible to nobody.
func ShownBy(kind string) (perm rbac.Permission, known bool) {
	perm, known = visibility[kind]
	return perm, known
}
