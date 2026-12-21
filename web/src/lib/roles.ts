/** Roles from weakest to strongest; each includes the ones before it (internal/identity/permissions.go). */
export const ROLES = [
  { id: 'viewer', label: 'Viewer', description: 'Sees locations, weather, history, warnings and rules' },
  { id: 'operator', label: 'Operator', description: 'Also manages locations, their sources and weather rules' },
  { id: 'manager', label: 'Manager', description: 'Also providers, MCP clients, publishing, and reads settings and the audit log' },
  { id: 'admin', label: 'Administrator', description: 'Everything, including users and settings' },
] as const

export type Role = (typeof ROLES)[number]['id']

/** strongestRole names the role that decides what a user may do. */
export function strongestRole(roles: readonly string[] | null | undefined): Role | undefined {
  return ROLES.findLast((r) => roles?.includes(r.id))?.id
}

export const roleLabel = (id: string | undefined) => ROLES.find((r) => r.id === id)?.label ?? id ?? 'No role'
