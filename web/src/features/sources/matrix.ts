import type { CapabilitySpec, Job, Location, Provider, ProviderType } from '@/lib/api/types'

/** The capabilities in the order the matrix lists them. */
export const CAPABILITIES = [
  'current_observation',
  'current_modeled',
  'hourly_forecast',
  'daily_forecast',
  'minute_forecast',
  'precipitation_nowcast',
  'historical_observations',
  'historical_modeled',
  'historical_forecasts',
  'weather_alerts',
  'air_quality',
  'pollen',
  'uv_index',
  'climate_normals',
  'weather_stations',
  'location_search',
  'reverse_geocoding',
] as const

/** Capabilities collected per location, so a priority order means something. */
export const PRIORITY_CAPABILITIES = new Set([
  'current_observation',
  'current_modeled',
  'hourly_forecast',
  'daily_forecast',
  'minute_forecast',
  'precipitation_nowcast',
  'historical_observations',
  'historical_modeled',
  'weather_alerts',
  'air_quality',
  'pollen',
  'uv_index',
])

/** Capabilities answered on demand or for the whole provider, not collected per location. */
const NOT_PER_LOCATION = new Set(['weather_stations', 'location_search', 'reverse_geocoding', 'climate_normals'])

export type CellState =
  | 'collecting' // a collection job runs for this location
  | 'supported' // offered and usable here; answered on demand or not collected yet
  | 'derived' // computed by Cirrus from another capability
  | 'failing' // offered, but the provider fails at the moment
  | 'credentials' // the provider needs an API key or terms acceptance first
  | 'region' // the provider does not cover the location
  | 'off' // turned off: the instance, the capability on it, or this location leaves it out
  | 'not-collecting' // the location does not collect at all
  | 'unsupported' // the provider does not offer it

export interface Cell {
  state: CellState
  spec?: CapabilitySpec
  job?: Job
  /** Why, in a sentence, for the tooltip and screen readers. */
  reason: string
}

const WORLDWIDE = /^worldwide/i

/**
 * covers guesses whether a provider covers the location. The API does not
 * say: a provider with a job or binding here does; a worldwide one does; for
 * the rest the coverage text is all there is, so it counts when it names the
 * location's country or region.
 */
export function covers(type: ProviderType | undefined, p: Provider | undefined, location: Location, jobs: readonly Job[]): boolean | undefined {
  if (!type) return undefined
  if (p && (jobs.some((j) => j.provider_id === p.id && j.location_id === location.id) || (location.bindings ?? []).some((b) => b.provider_id === p.id))) return true
  if (WORLDWIDE.test(type.coverage)) return true
  if (p && jobs.some((j) => j.provider_id === p.id && j.scope === `country:${location.country}`)) return true
  return undefined
}

/** regionalOK checks a capability limited to a region (pollen: "Europe") against the coverage we know. */
function regionalOK(spec: CapabilitySpec, location: Location): boolean | undefined {
  if (!spec.regional) return true
  if (/europe/i.test(spec.regional)) return EUROPE.has(location.country.toUpperCase()) || undefined
  return undefined
}

const EUROPE = new Set(
  'AD AL AT BA BE BG BY CH CY CZ DE DK EE ES FI FO FR GB GG GI GR HR HU IE IM IS IT JE LI LT LU LV MC MD ME MK MT NL NO PL PT RO RS RU SE SI SK SM UA VA XK'.split(' '),
)

/** cellOf says what a provider instance (or a provider kind without an instance) can do for a location. */
export function cellOf(capability: string, type: ProviderType | undefined, p: Provider | undefined, location: Location, jobs: readonly Job[]): Cell {
  const spec = type?.capabilities?.find((c) => c.capability === capability)
  if (!spec) return { state: 'unsupported', reason: 'Not offered by this provider' }
  if (!p) return { state: 'off', spec, reason: 'This provider is not set up' }
  if (!p.enabled) return { state: 'off', spec, reason: 'The provider is turned off' }
  if (!p.usable) {
    const creds = type?.credentials === 'required' || type?.terms_acceptance
    return { state: creds ? 'credentials' : 'off', spec, reason: p.problem || (creds ? 'Needs an API key or accepted terms' : 'The provider cannot be used') }
  }
  const caps = p.config?.capabilities ?? []
  if (caps.length > 0 && !caps.includes(capability)) return { state: 'off', spec, reason: 'Turned off for this provider' }
  const cov = covers(type, p, location, jobs)
  const reg = regionalOK(spec, location)
  if (reg === undefined && spec.regional) return { state: 'region', spec, reason: `Only in ${spec.regional}` }
  if (cov === undefined && !NOT_PER_LOCATION.has(capability)) return { state: 'region', spec, reason: `Coverage: ${type?.coverage ?? 'unknown'}` }
  const only = location.collection?.[p.slug]
  if (only && !only.includes(capability) && !NOT_PER_LOCATION.has(capability)) return { state: 'off', spec, reason: 'Left out for this location' }
  if (!location.collect && PRIORITY_CAPABILITIES.has(capability) && spec.mode !== 'derived') return { state: 'not-collecting', spec, reason: 'This location does not collect weather' }
  const job = jobs.find((j) => j.provider_id === p.id && j.capability === capability && (j.location_id === location.id || !j.location_id))
  if (p.health === 'failing' || (job && job.consecutive_failures > 0)) return { state: 'failing', spec, job, reason: job?.last_error || p.last_error || 'Temporarily unavailable' }
  if (spec.mode === 'derived') return { state: 'derived', spec, reason: spec.notes || 'Computed by Cirrus' }
  if (job) return { state: 'collecting', spec, job, reason: spec.notes || 'Collected for this location' }
  return { state: 'supported', spec, reason: spec.notes || (spec.mode === 'separate' ? 'Fetched separately' : 'Available') }
}

/** offers lists the usable provider instances that may answer a capability for the location, in the server's sense. */
export function candidates(capability: string, types: readonly ProviderType[], providers: readonly Provider[], location: Location, jobs: readonly Job[]): Provider[] {
  return providers.filter((p) => {
    const s = cellOf(
      capability,
      types.find((t) => t.type === p.type),
      p,
      location,
      jobs,
    ).state
    return s === 'collecting' || s === 'supported' || s === 'derived' || s === 'failing' || s === 'not-collecting'
  })
}

/** offering lists the provider instances whose kind declares a capability, usable or not. */
export function offering(capability: string, types: readonly ProviderType[], providers: readonly Provider[]): Provider[] {
  return providers.filter((p) => types.find((t) => t.type === p.type)?.capabilities?.some((c) => c.capability === capability))
}
