import { infiniteQueryOptions, keepPreviousData, queryOptions } from '@tanstack/react-query'
import type { ApiToken, AuthSession, LinkedIdentity } from './auth-types'
import { api, request, type QueryOf } from './client'

/**
 * Queries of the API. Keys start with the collection, then 'list' or 'one':
 * ['users', 'list'], ['users', 'one', id]. lib/live.ts marks them stale by
 * these prefixes when something changes. Everything read about the weather of
 * a location sits below ['weather', <location ID>], which the `weather`
 * change of that location makes stale.
 */

export const versionQuery = queryOptions({ queryKey: ['version'], queryFn: ({ signal }) => api.get('/version', { signal }), staleTime: Infinity })

export const healthQuery = queryOptions({ queryKey: ['health'], queryFn: ({ signal }) => api.get('/health', { signal }), refetchInterval: 15_000 })

export const usersQuery = queryOptions({
  queryKey: ['users', 'list'],
  queryFn: async ({ signal }) => (await api.get('/users', { signal })).items ?? [],
})

export type AuditFilters = Omit<QueryOf<'/audit-events'>, 'cursor' | 'limit'>

export const auditQuery = (filters: AuditFilters) =>
  infiniteQueryOptions({
    queryKey: ['audit', 'list', filters],
    queryFn: ({ pageParam, signal }) => api.get('/audit-events', { query: { ...filters, cursor: pageParam, limit: 50 }, signal }),
    initialPageParam: undefined as string | undefined,
    getNextPageParam: (last) => last.next_cursor,
  })

export const authSessionsQuery = queryOptions({
  queryKey: ['auth-sessions'],
  queryFn: ({ signal }) => request<AuthSession[]>('/auth/sessions', { signal }),
})

export const identitiesQuery = queryOptions({
  queryKey: ['auth-identities'],
  queryFn: async ({ signal }) => (await request<{ identities: LinkedIdentity[] }>('/auth/identities', { signal })).identities,
})

export const tokensQuery = queryOptions({
  queryKey: ['tokens'],
  queryFn: ({ signal }) => request<ApiToken[]>('/auth/tokens', { signal }),
})

// ---- Settings --------------------------------------------------------------------

/** Display preferences (service name, zone, formats, units, default location), readable by everyone who sees the weather. */
export const preferencesQuery = queryOptions({ queryKey: ['settings', 'preferences'], queryFn: ({ signal }) => api.get('/preferences', { signal }), staleTime: 60_000 })

export const generalSettingsVersionedQuery = queryOptions({ queryKey: ['settings', 'general', 'versioned'], queryFn: ({ signal }) => api.getVersioned('/settings/general', { signal }) })
export const unitSettingsVersionedQuery = queryOptions({ queryKey: ['settings', 'units', 'versioned'], queryFn: ({ signal }) => api.getVersioned('/settings/units', { signal }) })
export const collectionSettingsVersionedQuery = queryOptions({ queryKey: ['settings', 'collection', 'versioned'], queryFn: ({ signal }) => api.getVersioned('/settings/collection', { signal }) })
export const retentionSettingsVersionedQuery = queryOptions({ queryKey: ['settings', 'retention', 'versioned'], queryFn: ({ signal }) => api.getVersioned('/settings/retention', { signal }) })
export const networkSettingsVersionedQuery = queryOptions({ queryKey: ['settings', 'network', 'versioned'], queryFn: ({ signal }) => api.getVersioned('/settings/network', { signal }) })
export const pulseSettingsVersionedQuery = queryOptions({ queryKey: ['settings', 'pulse', 'versioned'], queryFn: ({ signal }) => api.getVersioned('/settings/pulse', { signal }) })

// ---- Providers -------------------------------------------------------------------

export const providersQuery = queryOptions({
  queryKey: ['providers', 'list'],
  queryFn: async ({ signal }) => (await api.get('/providers', { signal })).items ?? [],
})

export const providerQuery = (id: string) =>
  queryOptions({ queryKey: ['providers', 'one', id], queryFn: ({ signal }) => api.getVersioned('/providers/{id}', { path: { id }, signal }) })

/** The kinds of provider Cirrus supports, with licence, attribution and capabilities. They change only with a new release. */
export const providerTypesQuery = queryOptions({
  queryKey: ['provider-types'],
  queryFn: async ({ signal }) => (await api.get('/provider-types', { signal })).items ?? [],
  staleTime: Infinity,
})

export const providerSitesQuery = (id: string, q: QueryOf<'/providers/{id}/sites'>) =>
  queryOptions({
    queryKey: ['providers', 'sites', id, q],
    queryFn: async ({ signal }) => (await api.get('/providers/{id}/sites', { path: { id }, query: q, signal })).items ?? [],
  })

/** The metrics Cirrus knows: names, kinds, quantities and scopes. */
export const metricsQuery = queryOptions({
  queryKey: ['metrics'],
  queryFn: async ({ signal }) => (await api.get('/metrics', { signal })).items ?? [],
  staleTime: Infinity,
})

// ---- Locations -------------------------------------------------------------------

export const locationsQuery = (o: { removed?: boolean } = {}) =>
  queryOptions({
    queryKey: ['locations', 'list', o.removed ? 'removed' : 'saved'],
    queryFn: async ({ signal }) => (await api.get('/locations', { query: { removed: o.removed || undefined }, signal })).items ?? [],
  })

/** A location by ID, slug or alias, with the entity tag an update names. */
export const locationQuery = (ref: string) =>
  queryOptions({ queryKey: ['locations', 'one', ref], queryFn: ({ signal }) => api.getVersioned('/locations/{id}', { path: { id: ref }, signal }) })

export const placesQuery = (q: string) =>
  queryOptions({
    queryKey: ['places', q],
    queryFn: async ({ signal }) => (await api.get('/places', { query: { q, limit: 8 }, signal })).items ?? [],
    enabled: q.trim().length >= 2,
    staleTime: 5 * 60_000,
    placeholderData: keepPreviousData,
  })

// ---- Weather of a location ---------------------------------------------------------

/** Units of an answer: the configured ones (undefined) or a preset. */
export type UnitsParam = 'metric' | 'imperial' | 'canonical' | undefined

export const currentQuery = (loc: string, units?: UnitsParam) =>
  queryOptions({ queryKey: ['weather', loc, 'current', units ?? ''], queryFn: ({ signal }) => api.get('/locations/{id}/current', { path: { id: loc }, query: { units }, signal }) })

export const forecastQuery = (loc: string, q: Omit<QueryOf<'/locations/{id}/forecast'>, 'metrics'> = {}) =>
  queryOptions({
    queryKey: ['weather', loc, 'forecast', q],
    queryFn: ({ signal }) => api.get('/locations/{id}/forecast', { path: { id: loc }, query: q, signal }),
  })

export const compareQuery = (loc: string, metric: string, hours = 72) =>
  queryOptions({
    queryKey: ['weather', loc, 'compare', metric, hours],
    queryFn: ({ signal }) => api.get('/locations/{id}/compare', { path: { id: loc }, query: { metric, hours }, signal }),
    placeholderData: keepPreviousData,
  })

export const forecastAtQuery = (loc: string, q: QueryOf<'/locations/{id}/forecast-at'>) =>
  queryOptions({
    queryKey: ['weather', loc, 'forecast-at', q],
    queryFn: ({ signal }) => api.get('/locations/{id}/forecast-at', { path: { id: loc }, query: q, signal }),
    enabled: !!q.at,
    staleTime: Infinity,
  })

export const snapshotsQuery = (loc: string, q: QueryOf<'/locations/{id}/snapshots'>) =>
  queryOptions({
    queryKey: ['weather', loc, 'snapshots', q],
    queryFn: async ({ signal }) => (await api.get('/locations/{id}/snapshots', { path: { id: loc }, query: q, signal })).items ?? [],
    enabled: !!q.provider,
  })

/** History of a period. `metrics` and `classification` are lists, sent comma-separated. */
export const historyQuery = (loc: string, q: QueryOf<'/locations/{id}/history'>) =>
  queryOptions({
    queryKey: ['weather', loc, 'history', q],
    queryFn: ({ signal }) => api.get('/locations/{id}/history', { path: { id: loc }, query: q, signal }),
    enabled: !!q.from && !!q.to,
    placeholderData: keepPreviousData,
  })

export const statisticsQuery = (loc: string, q: QueryOf<'/locations/{id}/statistics'>) =>
  queryOptions({
    queryKey: ['weather', loc, 'statistics', q],
    queryFn: ({ signal }) => api.get('/locations/{id}/statistics', { path: { id: loc }, query: q, signal }),
    enabled: !!q.from && !!q.to,
    placeholderData: keepPreviousData,
  })

export const accuracyQuery = (loc: string, q: QueryOf<'/locations/{id}/accuracy'>) =>
  queryOptions({
    queryKey: ['weather', loc, 'accuracy', q],
    queryFn: ({ signal }) => api.get('/locations/{id}/accuracy', { path: { id: loc }, query: q, signal }),
    enabled: !!q.from && !!q.to,
    placeholderData: keepPreviousData,
  })

export const nearbyQuery = (loc: string, radiusKm = 10) =>
  queryOptions({
    queryKey: ['weather', loc, 'nearby', radiusKm],
    queryFn: ({ signal }) => api.get('/locations/{id}/nearby', { path: { id: loc }, query: { radius_km: radiusKm }, signal }),
  })

export const airQuery = (loc: string, hours = 48) =>
  queryOptions({ queryKey: ['weather', loc, 'air', hours], queryFn: ({ signal }) => api.get('/locations/{id}/air', { path: { id: loc }, query: { hours }, signal }) })

export const sunQuery = (loc: string, days = 7, date?: string) =>
  queryOptions({
    queryKey: ['weather', loc, 'sun', days, date ?? ''],
    queryFn: async ({ signal }) => (await api.get('/locations/{id}/sun', { path: { id: loc }, query: { days, date }, signal })).items ?? [],
    staleTime: 60 * 60_000,
  })

// ---- Collection ------------------------------------------------------------------

export const jobsQuery = (location?: string) =>
  queryOptions({
    queryKey: ['jobs', location ?? 'all'],
    queryFn: async ({ signal }) => (await api.get('/jobs', { query: { location }, signal })).items ?? [],
  })

export const backfillsQuery = (location?: string) =>
  queryOptions({
    queryKey: ['backfills', location ?? 'all'],
    queryFn: async ({ signal }) => (await api.get('/backfills', { query: { location }, signal })).items ?? [],
  })

// ---- Warnings and rules ------------------------------------------------------------

export const alertsQuery = (q: QueryOf<'/alerts'> = {}) =>
  queryOptions({
    queryKey: ['alerts', 'list', q],
    queryFn: async ({ signal }) => (await api.get('/alerts', { query: q, signal })).items ?? [],
  })

/** Official warnings in force (upcoming and active), of every location. */
export const activeAlertsQuery = alertsQuery({ in_force: true })

export const alertQuery = (id: string) => queryOptions({ queryKey: ['alerts', 'one', id], queryFn: ({ signal }) => api.get('/alerts/{id}', { path: { id }, signal }) })

export const rulesQuery = queryOptions({
  queryKey: ['rules', 'list'],
  queryFn: async ({ signal }) => (await api.get('/rules', { signal })).items ?? [],
})

export const ruleQuery = (id: string) => queryOptions({ queryKey: ['rules', 'one', id], queryFn: ({ signal }) => api.getVersioned('/rules/{id}', { path: { id }, signal }) })

export const ruleStatesQuery = (q: QueryOf<'/rule-states'> = {}) =>
  queryOptions({
    queryKey: ['rule-states', q],
    queryFn: async ({ signal }) => (await api.get('/rule-states', { query: q, signal })).items ?? [],
  })

export const ruleHistoryQuery = (q: QueryOf<'/rule-history'> = {}) =>
  queryOptions({
    queryKey: ['rule-history', q],
    queryFn: async ({ signal }) => (await api.get('/rule-history', { query: q, signal })).items ?? [],
  })

// ---- MCP and publishing ------------------------------------------------------------

export const mcpClientsQuery = queryOptions({
  queryKey: ['mcp-clients', 'list'],
  queryFn: async ({ signal }) => (await api.get('/mcp-clients', { signal })).items ?? [],
})

export const mcpToolsQuery = queryOptions({
  queryKey: ['mcp-clients', 'tools'],
  queryFn: async ({ signal }) => (await api.get('/mcp-tools', { signal })).items ?? [],
  staleTime: Infinity,
})

/** Recent requests of MCP clients, newest first. Requests do not announce themselves, so the list is refreshed now and then. */
export const mcpRequestsQuery = (client?: string, limit = 50) =>
  queryOptions({
    queryKey: ['mcp-clients', 'requests', client ?? 'all', limit],
    queryFn: async ({ signal }) => (await api.get('/mcp-requests', { query: { client, limit }, signal })).items ?? [],
    refetchInterval: 15_000,
  })

export const pulseStatusQuery = queryOptions({ queryKey: ['published_event', 'pulse'], queryFn: ({ signal }) => api.get('/publishing/pulse', { signal }), refetchInterval: 10_000 })

export const publishedEventsQuery = (location?: string) =>
  queryOptions({
    queryKey: ['published_event', 'list', location ?? 'all'],
    queryFn: async ({ signal }) => (await api.get('/publishing/events', { query: { limit: 100, location }, signal })).items ?? [],
  })

export const eventTypesQuery = queryOptions({
  queryKey: ['event-types'],
  queryFn: async ({ signal }) => (await api.get('/publishing/event-types', { signal })).items ?? [],
  staleTime: Infinity,
})

export const webhooksQuery = queryOptions({
  queryKey: ['webhook', 'list'],
  queryFn: async ({ signal }) => (await api.get('/webhooks', { signal })).items ?? [],
})
