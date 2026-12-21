// Package identity holds people who sign in to Cirrus, their roles and
// what each role may do. MCP clients are not people: they live in package
// clients and never hold these permissions.
package identity

import "github.com/aurimasniekis/go-x/auth/rbac"

// Domain is the only RBAC domain: Cirrus has no tenants.
const Domain = "cirrus"

// Permissions. Every API operation names exactly one.
//
//nolint:gochecknoglobals // read-only definitions
var (
	// WeatherRead shows locations, their weather, history, warnings and
	// rule states. Exact coordinates of private locations need
	// LocationsManage.
	WeatherRead = rbac.Permission{Object: "weather", Action: "read"}
	// LocationsManage adds, edits and removes locations, chooses their
	// sources and starts collection and backfills.
	LocationsManage = rbac.Permission{Object: "locations", Action: "manage"}
	// ProvidersManage configures provider instances and their credentials.
	ProvidersManage = rbac.Permission{Object: "providers", Action: "manage"}
	RulesRead       = rbac.Permission{Object: "rules", Action: "read"}
	// RulesManage creates, edits, tests and removes rules.
	RulesManage   = rbac.Permission{Object: "rules", Action: "manage"}
	ClientsRead   = rbac.Permission{Object: "clients", Action: "read"}
	ClientsManage = rbac.Permission{Object: "clients", Action: "manage"}
	// PublishingRead shows Pulse status, webhooks and published events.
	PublishingRead = rbac.Permission{Object: "publishing", Action: "read"}
	// PublishingManage configures Pulse and webhooks.
	PublishingManage = rbac.Permission{Object: "publishing", Action: "manage"}
	SettingsRead     = rbac.Permission{Object: "settings", Action: "read"}
	SettingsManage   = rbac.Permission{Object: "settings", Action: "manage"}
	UsersManage      = rbac.Permission{Object: "users", Action: "manage"}
	AuditRead        = rbac.Permission{Object: "audit", Action: "read"}
	// Terralink lets an API token manage configuration through TerraLink.
	Terralink = rbac.Permission{Object: "terralink", Action: "manage"}
)

// Roles, from weakest to strongest.
const (
	RoleViewer rbac.Role = "viewer"
	// RoleOperator also manages locations and rules.
	RoleOperator rbac.Role = "operator"
	RoleManager  rbac.Role = "manager"
	RoleAdmin    rbac.Role = "admin"
)

// Policy returns the permissions of every role.
func Policy() rbac.Policy {
	viewer := []rbac.Permission{WeatherRead, RulesRead}
	operator := append([]rbac.Permission{LocationsManage, RulesManage}, viewer...)
	manager := append([]rbac.Permission{
		ProvidersManage, ClientsRead, ClientsManage, PublishingRead, PublishingManage, SettingsRead, AuditRead,
	}, operator...)
	return rbac.Policy{
		Roles: map[rbac.Role][]rbac.Permission{
			RoleViewer:   viewer,
			RoleOperator: operator,
			RoleManager:  manager,
			RoleAdmin:    {{Object: "*", Action: "*"}},
		},
		Order: []rbac.Role{RoleViewer, RoleOperator, RoleManager, RoleAdmin},
	}
}

// ValidRole reports whether r is a role of the policy.
func ValidRole(r rbac.Role) bool {
	_, ok := Policy().Roles[r]
	return ok
}
