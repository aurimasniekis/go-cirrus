import type { LucideIcon } from 'lucide-react'
import { BellRing, ChartLine, House, MapPin, Radio, Settings } from 'lucide-react'
import type { Me } from '@/lib/api/auth-types'
import { can, type Permission } from '@/lib/session'

export interface NavItem {
  id: string
  to: '/' | '/locations' | '/history' | '/rules' | '/integrations' | '/settings'
  label: string
  /** Shorter label for the phone tab bar. */
  short?: string
  icon: LucideIcon
  shortcut: string
  /** Hidden unless the session holds this permission. */
  perm?: Permission
  /** Shown when the session holds any of these instead (pages with tabs of different permissions). */
  anyPerm?: Permission[]
  keywords?: string[]
}

/** The whole navigation: sidebar, tab bar, palette and shortcuts. Everything else lives under Settings. */
export const mainNav: NavItem[] = [
  { id: 'home', to: '/', label: 'Home', icon: House, shortcut: 'g h', perm: 'weather:read', keywords: ['dashboard', 'now', 'current', 'forecast', 'overview'] },
  { id: 'locations', to: '/locations', label: 'Locations', icon: MapPin, shortcut: 'g l', perm: 'weather:read', keywords: ['places', 'sources', 'stations', 'forecast', 'compare'] },
  { id: 'history', to: '/history', label: 'History', icon: ChartLine, shortcut: 'g y', perm: 'weather:read', keywords: ['past', 'observations', 'statistics', 'accuracy', 'export'] },
  { id: 'rules', to: '/rules', label: 'Rules & Alerts', short: 'Alerts', icon: BellRing, shortcut: 'g r', perm: 'weather:read', keywords: ['warnings', 'meteoalarm', 'rules', 'thresholds'] },
  {
    id: 'integrations',
    to: '/integrations',
    label: 'MCP & Events',
    short: 'MCP',
    icon: Radio,
    shortcut: 'g m',
    anyPerm: ['clients:read', 'publishing:read'],
    keywords: ['mcp', 'clients', 'pulse', 'webhooks', 'publishing', 'claude'],
  },
  { id: 'settings', to: '/settings', label: 'Settings', icon: Settings, shortcut: 'g s', keywords: ['preferences', 'administration', 'providers', 'units'] },
]

/** visible keeps the entries the session may open. */
export function visible<T extends { perm?: Permission; anyPerm?: Permission[] }>(items: readonly T[], me: Me | undefined): T[] {
  return items.filter((i) => (!i.perm || can(me, i.perm)) && (!i.anyPerm || i.anyPerm.some((p) => can(me, p))))
}
