import { useQuery } from '@tanstack/react-query'
import { api } from '@/lib/api/client'
import { activeAlertsQuery, jobsQuery, ruleStatesQuery } from '@/lib/api/queries'
import type { Alert, Job, Location, LocationInput, RuleState } from '@/lib/api/types'
import { useAppMutation } from '@/lib/mutation'
import { useCan } from '@/lib/session'

/** toInput is a location as the update takes it, keeping what a form does not show. */
export function toInput(l: Location): LocationInput {
  return {
    name: l.name,
    slug: l.slug,
    description: l.description,
    admin: l.admin,
    country: l.country,
    latitude: l.latitude,
    longitude: l.longitude,
    elevation: l.elevation,
    timezone: l.timezone,
    privacy: l.privacy,
    tags: l.tags ?? [],
    collect: l.collect,
    kind: l.kind,
    position: l.position,
    sources: l.sources ?? {},
    collection: l.collection ?? {},
  }
}

export const PRIVACY: { value: Location['privacy']; label: string; description: string }[] = [
  { value: 'exact', label: 'Exact', description: 'MCP clients, events and webhooks may see the coordinates (if the client may).' },
  { value: 'approximate', label: 'Approximate', description: 'Coordinates outside management are rounded to 0.01°, about 1 km.' },
  { value: 'private', label: 'Private', description: 'Coordinates are never shown outside management.' },
]

export const privacyLabel = (p: Location['privacy']) => PRIVACY.find((x) => x.value === p)?.label ?? p

/** slugify makes a slug from a name, as the server does by default. */
export function slugify(name: string): string {
  return name
    .normalize('NFKD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 63)
}

/** formatCoords writes coordinates to the precision the privacy allows to be shown. */
export function formatCoords(l: Pick<Location, 'latitude' | 'longitude'>, digits = 4): string {
  const ns = l.latitude >= 0 ? 'N' : 'S'
  const ew = l.longitude >= 0 ? 'E' : 'W'
  return `${Math.abs(l.latitude).toFixed(digits)}° ${ns}, ${Math.abs(l.longitude).toFixed(digits)}° ${ew}`
}

/** Counts of the things beside each location in lists: warnings in force, triggered rules, failing jobs. */
export interface LocationStatus {
  warnings: Alert[]
  triggered: RuleState[]
  jobs: Job[]
  failingJobs: Job[]
  lastSuccess?: string
}

/**
 * useLocationStatus gathers warnings, rule states and collection jobs of all
 * locations once, and answers per location.
 */
export function useLocationStatus() {
  const alerts = useQuery(activeAlertsQuery)
  const rules = useQuery({ ...ruleStatesQuery(), enabled: useCan('rules:read') })
  const jobs = useQuery(jobsQuery())
  return (l: Pick<Location, 'id' | 'slug'>): LocationStatus => {
    const mine = (jobs.data ?? []).filter((j) => j.location_id === l.id)
    const last = mine.map((j) => j.last_success_at).filter((t): t is string => !!t)
    return {
      warnings: (alerts.data ?? []).filter((a) => (a.locations ?? []).some((x) => x.location === l.slug)),
      triggered: (rules.data ?? []).filter((s) => s.location === l.slug && s.state === 'active'),
      jobs: mine,
      failingJobs: mine.filter((j) => j.consecutive_failures > 0),
      lastSuccess: last.sort().at(-1),
    }
  }
}

/** useCollectNow asks the collector to fetch a location's data now. */
export function useCollectNow() {
  return useAppMutation({
    mutationFn: (slug: string) => api.post('/jobs/run', { body: { location: slug } }),
    invalidate: [['jobs']],
    success: (r) => (r.jobs ? `Collecting now: ${r.jobs} ${r.jobs === 1 ? 'job' : 'jobs'} started.` : 'Nothing to collect for this location.'),
  })
}

/** useRemoveLocation removes a location, or with purge deletes the history of a removed one. */
export function useRemoveLocation() {
  return useAppMutation({
    mutationFn: ({ id, purge }: { id: string; name: string; purge?: boolean }) => api.delete('/locations/{id}', { path: { id }, query: { purge: purge || undefined } }),
    invalidate: [['locations'], ['jobs']],
    success: (_, v) => (v.purge ? `The history of ${v.name} was deleted.` : `${v.name} was removed. Its history is kept.`),
  })
}

/** useRestoreLocation revives a removed location with its history, by adding it again under its slug. */
export function useRestoreLocation() {
  return useAppMutation({
    mutationFn: (l: Location) => api.post('/locations', { body: toInput(l) }),
    invalidate: [['locations'], ['jobs']],
    success: (l) => `${l.name} is back, with its history.`,
  })
}
