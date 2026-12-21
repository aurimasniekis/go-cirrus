/**
 * Pure helpers of the MCP & Events page: connection snippets, tool groups,
 * event-type patterns and the example webhook delivery. No React here, so
 * they are tested on their own (helpers.test.ts).
 */

import type { McpClient } from '@/lib/api/types'

/** What stands in for a token that is not on screen. */
export const TOKEN_PLACEHOLDER = 'cirrus_mcp_…'

/** isSet tells a real time from an absent one; Go writes "not set" as its zero time. */
export const isSet = (t: string | null | undefined): t is string => !!t && !t.startsWith('0001')

/** mcpEndpoint is the MCP address of this installation. */
export const mcpEndpoint = (origin: string) => `${origin.replace(/\/+$/, '')}/mcp`

/** authHeader is the header every MCP request carries. */
export const authHeader = (token = TOKEN_PLACEHOLDER) => `Authorization: Bearer ${token}`

/** claudeCodeCommand adds Cirrus to Claude Code. */
export const claudeCodeCommand = (origin: string, token = TOKEN_PLACEHOLDER) => `claude mcp add --transport http cirrus ${mcpEndpoint(origin)} --header "${authHeader(token)}"`

/**
 * claudeDesktopConfig is the claude_desktop_config.json entry, through the
 * mcp-remote bridge. The token goes in env, and the header names the variable,
 * so the argument list itself holds no secret.
 */
export function claudeDesktopConfig(origin: string, token = TOKEN_PLACEHOLDER) {
  return JSON.stringify(
    {
      mcpServers: {
        cirrus: {
          command: 'npx',
          args: ['-y', 'mcp-remote', mcpEndpoint(origin), '--header', 'Authorization: Bearer ${CIRRUS_TOKEN}'],
          env: { CIRRUS_TOKEN: token },
        },
      },
    },
    null,
    2,
  )
}

export interface ToolInfo {
  name: string
  description?: string
}

export interface ToolGroup {
  label: string
  tools: ToolInfo[]
}

/** The tools of docs/mcp.md, in its groups. */
const TOOL_GROUPS: { label: string; tools: [string, string][] }[] = [
  {
    label: 'Discovery',
    tools: [
      ['list_locations', 'The locations the client can ask about'],
      ['get_location', 'A location: zone, country, sources, stations, coordinates as allowed'],
      ['search_locations', 'Places by name, among granted locations (and through geocoding, when arbitrary locations are allowed)'],
      ['list_providers', 'Weather sources, what each provides, licences and attribution'],
    ],
  },
  {
    label: 'Weather',
    tools: [
      ['get_current_weather', 'Conditions now: each value with provider, measured or modeled, time and freshness'],
      ['get_weather_forecast', 'Hourly or daily forecast, from one provider or by preference'],
      ['get_weather_summary', 'A short overview: now, the rest of today, tomorrow, warnings'],
      ['get_air_quality', 'Air quality indices, pollutants and pollen'],
      ['get_sun_times', 'Sunrise, sunset, twilight and daylight for dates'],
      ['get_nearby_readings', 'Road weather stations and river gauges near a location: extra local numbers, not its weather'],
    ],
  },
  {
    label: 'History',
    tools: [
      ['get_weather_history', 'Hourly observations or daily summaries of a period, measured vs. modeled marked'],
      ['get_weather_statistics', 'Extremes, means, totals and day counts (wet, frost, hot…) of a period, with missing dates'],
      ['compare_weather_periods', 'Two periods side by side, such as this December and last'],
      ['get_historical_forecast', 'The forecast as a provider made it at a past time'],
    ],
  },
  {
    label: 'Forecast comparison',
    tools: [
      ['compare_forecasts', "Several providers' forecasts hour by hour, with spread; never averaged"],
      ['get_forecast_accuracy', 'MAE, bias, RMSE and Brier per provider and lead time, against measurements'],
      ['get_forecast_changes', "How a provider's forecast changed since an earlier one"],
    ],
  },
  {
    label: 'Warnings and rules',
    tools: [
      ['get_weather_alerts', "Official warnings in force, verbatim, with issuer, time of issue and the provider's notice"],
      ['get_active_weather_rules', "The owner's rules that hold now (the owner's thresholds, not warnings)"],
    ],
  },
  {
    label: 'Planning',
    tools: [['find_weather_windows', 'Periods matching conditions (temperature, wind, rain, daylight) for a duration']],
  },
]

const DESCRIPTIONS = new Map(TOOL_GROUPS.flatMap((g) => g.tools))

/** toolDescription is what a tool answers, when the documentation knows it. */
export const toolDescription = (name: string) => DESCRIPTIONS.get(name)

/**
 * groupTools sorts the tools the server offers into the documented groups.
 * Tools the documentation does not know go to "Other", as do `extra` ones
 * (stored on a client, but no longer offered), so they can still be removed.
 */
export function groupTools(offered: readonly string[], extra: readonly string[] = []): ToolGroup[] {
  const all = [...offered, ...extra.filter((t) => !offered.includes(t))]
  const groups: ToolGroup[] = TOOL_GROUPS.map((g) => ({
    label: g.label,
    tools: g.tools.filter(([n]) => all.includes(n)).map(([name, description]) => ({ name, description })),
  }))
  const known = new Set(TOOL_GROUPS.flatMap((g) => g.tools.map(([n]) => n)))
  const other = all.filter((t) => !known.has(t)).map((name) => ({ name }))
  if (other.length) groups.push({ label: 'Other', tools: other })
  return groups.filter((g) => g.tools.length)
}

/** isPattern tells a pattern such as alert.* from an exact event name. */
export const isPattern = (s: string) => /[*?[]/.test(s)

/**
 * matchesPattern matches an event name as the server does (Go's path.Match):
 * `*` is any run of characters, `?` one character, `[…]` a class.
 */
export function matchesPattern(pattern: string, name: string): boolean {
  let re = ''
  for (let i = 0; i < pattern.length; i++) {
    const c = pattern.charAt(i)
    if (c === '*') re += '[^/]*'
    else if (c === '?') re += '[^/]'
    else if (c === '[') {
      const end = pattern.indexOf(']', i + 2)
      if (end < 0) return false // Go: a bad pattern matches nothing.
      // Go and JavaScript classes agree: ranges, and ^ to negate.
      re += `[${pattern.slice(i + 1, end)}]`
      i = end
    } else re += c.replace(/[.+^${}()|\\/]/g, '\\$&')
  }
  try {
    return new RegExp(`^${re}$`).test(name)
  } catch {
    return false
  }
}

/** matchesFilters is whether a webhook with these filters receives an event; none means every event but tests. */
export function matchesFilters(filters: readonly string[] | null | undefined, name: string): boolean {
  if (!filters?.length) return name !== 'webhook.test'
  return filters.some((f) => matchesPattern(f, name))
}

/** domainOf is the first part of an event name: weather, alert, rule, provider or webhook. */
export const domainOf = (name: string) => name.split('.')[0] ?? name

/** eventName turns a CloudEvents type (cirrus.rule.triggered.v1) into its short name (rule.triggered). */
export const eventName = (type: string) => type.replace(/^cirrus\./, '').replace(/\.v\d+$/, '')

/** subjectWith fills the prefix into a subject template such as <prefix>.rule.triggered.<location>. */
export const subjectWith = (template: string, prefix: string) => template.replace('<prefix>', prefix || 'evt.cirrus')

/**
 * exampleDelivery is a made-up webhook body for a triggered rule: the
 * CloudEvents envelope of docs/event-model.md, with demo data.
 */
export function exampleDelivery(prefix = 'evt.cirrus', location = 'home', time = '2026-12-21T14:05:00Z') {
  return {
    id: 'pev_01jgexample0000000000000000',
    source: 'cirrus',
    type: 'cirrus.rule.triggered.v1',
    subject: `${prefix || 'evt.cirrus'}.rule.triggered.${location}`,
    time,
    specversion: '1.0',
    data: {
      location: { id: 'loc_01example', slug: location, name: 'Home', timezone: 'Europe/Vilnius', latitude: 54.69, longitude: 25.28, tags: ['family'] },
      rule: 'rain-soon',
      rule_name: 'Rain within two hours',
      severity: 'info',
      state: 'active',
      previous_state: 'pending',
      conditions: [{ condition: 'max forecast precipitation probability over the next 2 h ≥ 70 %', met: true, value: 85, source: 'met-norway' }],
    },
  }
}

/** The headers of a delivery, with placeholders for the values that change. */
export const DELIVERY_HEADERS = [
  ['Content-Type', 'application/json'],
  ['Cirrus-Signature', 't=<unix seconds>,v1=<hex HMAC-SHA256 of "<t>.<body>">'],
  ['Cirrus-Event-Id', 'pev_…'],
  ['Cirrus-Event-Type', 'rule.triggered'],
  ['Cirrus-Delivery-Id', 'whd_…'],
] as const

/** locationScope says in a few words which locations a client may ask about. */
export function locationScope(c: Pick<McpClient, 'all_locations' | 'arbitrary_locations' | 'locations'>): string {
  const n = c.locations?.length ?? 0
  const granted = c.all_locations ? 'All locations' : n === 0 ? 'No locations' : n === 1 ? (c.locations?.[0]?.name ?? '1 location') : `${n} locations`
  return c.arbitrary_locations ? `${granted} + any point` : granted
}

/** COORDINATES are the choices of what a client sees of a location's position. */
export const COORDINATES = [
  { value: 'exact', label: 'Exact', description: 'As stored.' },
  { value: 'approximate', label: 'Approximate', description: 'Rounded to 0.01°, about 1 km.' },
  { value: 'hidden', label: 'Hidden', description: 'No coordinates at all.' },
] as const

export const coordinatesLabel = (v: string) => COORDINATES.find((c) => c.value === v)?.label ?? v

/** wholeNumber reads an optional whole number field: undefined when empty, NaN when not a whole number in range. */
export function wholeNumber(s: string, min: number, max: number): number | undefined {
  const t = s.trim()
  if (t === '') return undefined
  if (!/^\d+$/.test(t)) return NaN
  const n = Number(t)
  return n >= min && n <= max ? n : NaN
}

/** localDay is the date of an instant in this browser's zone, for a date field. */
export function localDay(t: string | undefined): string {
  if (!isSet(t)) return ''
  const d = new Date(t)
  if (Number.isNaN(d.getTime())) return ''
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}

/** endOfDay is the last second of a date in this browser's zone, as an instant. */
export const endOfDay = (day: string) => (day ? new Date(`${day}T23:59:59`).toISOString() : undefined)
