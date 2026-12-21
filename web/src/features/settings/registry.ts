import type { LucideIcon } from 'lucide-react'
import { Activity, Archive, CloudSun, Gauge, Info, KeyRound, Network, Ruler, ScrollText, ShieldCheck, Users } from 'lucide-react'
import type { FileRouteTypes } from '@/routeTree.gen'
import type { Permission } from '@/lib/session'

export interface SettingsEntry {
  id: string
  to: Extract<FileRouteTypes['to'], `/settings/${string}`>
  label: string
  icon: LucideIcon
  /** One short line for the list on phones and the command palette. */
  description: string
  group: SettingsGroup
  /** Hidden unless the session holds this permission. Leave out for pages about the user's own account. */
  perm?: Permission
  /** Extra words the command palette matches. */
  keywords?: string[]
}

/** Groups in the order they are shown. */
export const SETTINGS_GROUPS = ['General', 'Weather', 'Access', 'System'] as const
export type SettingsGroup = (typeof SETTINGS_GROUPS)[number]

/**
 * Every settings page. The sub-navigation, the list on phones and the command
 * palette are made from it. To add a page, create
 * src/routes/_app/settings.<id>.tsx and add a line here.
 */
export const settingsPages: SettingsEntry[] = [
  {
    id: 'general',
    to: '/settings/general',
    label: 'General',
    icon: Info,
    group: 'General',
    description: 'Name, time zone, formats, default location and contact',
    keywords: ['about', 'theme', 'dark', 'light', 'version', 'timezone', 'time zone', 'date format', 'contact', 'user agent', 'home location'],
  },
  {
    id: 'providers',
    to: '/settings/providers',
    label: 'Weather Providers',
    icon: CloudSun,
    group: 'Weather',
    perm: 'weather:read',
    description: 'Sources of weather data, their credentials, terms and health',
    keywords: ['providers', 'sources', 'open-meteo', 'meteo.lt', 'met norway', 'meteoalarm', 'api key', 'licence', 'attribution', 'terms'],
  },
  {
    id: 'units',
    to: '/settings/units',
    label: 'Units',
    icon: Ruler,
    group: 'Weather',
    perm: 'settings:read',
    description: 'Temperature, wind, precipitation and pressure units',
    keywords: ['celsius', 'fahrenheit', 'metric', 'imperial', 'km/h', 'mph', 'hpa', 'inches'],
  },
  {
    id: 'collection',
    to: '/settings/collection',
    label: 'Collection',
    icon: Gauge,
    group: 'Weather',
    perm: 'settings:read',
    description: 'Concurrency, stations, backfill and forecast snapshots',
    keywords: ['collection', 'concurrency', 'backfill', 'snapshots', 'stations', 'temporary', 'warnings', 'jobs'],
  },
  { id: 'users', to: '/settings/users', label: 'Users & Access', icon: Users, group: 'Access', perm: 'users:manage', description: 'Who can sign in and what they may do', keywords: ['roles', 'accounts', 'admin', 'permissions'] },
  {
    id: 'authentication',
    to: '/settings/authentication',
    label: 'Authentication',
    icon: ShieldCheck,
    group: 'Access',
    description: 'Your password, two-factor and sessions',
    keywords: ['2fa', 'totp', 'mfa', 'recovery codes', 'sign-in', 'profile', 'account', 'sso', 'oidc'],
  },
  { id: 'tokens', to: '/settings/tokens', label: 'API Tokens', icon: KeyRound, group: 'Access', description: 'Access for scripts and Terraform', keywords: ['bearer', 'terraform', 'automation', 'terralink'] },
  {
    id: 'retention',
    to: '/settings/retention',
    label: 'Storage & Retention',
    icon: Archive,
    group: 'System',
    perm: 'settings:read',
    description: 'How long observations, forecasts and logs are kept',
    keywords: ['retention', 'cleanup', 'delete', 'storage', 'days', 'keep', 'audit', 'deliveries', 'snapshots', 'observations'],
  },
  {
    id: 'network',
    to: '/settings/network',
    label: 'Network',
    icon: Network,
    group: 'System',
    perm: 'settings:read',
    description: 'Private addresses providers and webhooks may reach',
    keywords: ['network', 'cidr', 'private', 'http', 'self-hosted', 'webhooks', 'allow'],
  },
  { id: 'audit', to: '/settings/audit', label: 'Audit Logs', icon: ScrollText, group: 'System', perm: 'audit:read', description: 'Who did what, and when', keywords: ['history', 'events', 'security'] },
  { id: 'health', to: '/settings/health', label: 'System Health', icon: Activity, group: 'System', perm: 'settings:read', description: 'Checks of the server, providers and outbox', keywords: ['status', 'database', 'disk', 'outbox'] },
]
