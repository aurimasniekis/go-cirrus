import * as React from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { api, ApiError } from '@/lib/api/client'
import type { BindInput, Location, LocationInput } from '@/lib/api/types'
import { useAppMutation } from '@/lib/mutation'
import { toInput } from '@/features/locations/model'

/** Messages for a location changed by someone else since the page loaded it. */
export const isConflict = (e: unknown) => e instanceof ApiError && (e.status === 412 || e.status === 409)

/**
 * useLocationWrites updates a location's sources and bindings with the
 * entity tag the page loaded. Each write returns the next tag, which the
 * following write uses until the page reloads the location, so two quick
 * changes in a row do not conflict with each other.
 */
export function useLocationWrites(location: Location, etag: string) {
  const qc = useQueryClient()
  const [latest, setLatest] = React.useState<{ base: string; etag: string }>()
  const current = latest && latest.base === etag ? latest.etag : etag
  const store = (tag: string, data: Location) => {
    setLatest({ base: etag, etag: tag })
    qc.setQueriesData<{ data: Location; etag: string }>({ queryKey: ['locations', 'one'] }, (old) => (old && old.data.id === data.id ? { data, etag: tag } : old))
  }
  const invalidate = [['locations'], ['weather', location.id], ['jobs']]

  const saveSources = useAppMutation({
    mutationFn: async (sources: Record<string, string[]>) => {
      const body: LocationInput = { ...toInput(location), sources }
      return api.putVersioned('/locations/{id}', { path: { id: location.id }, body, ifMatch: current })
    },
    onSuccess: (r) => store(r.etag, r.data),
    invalidate,
    success: 'Source order saved.',
    silentErrors: true,
  })

  const bind = useAppMutation({
    mutationFn: (body: BindInput) => api.postVersioned('/locations/{id}/bindings', { path: { id: location.id }, body }),
    onSuccess: (r) => store(r.etag, r.data),
    invalidate,
    success: (_, v) => (v.code ? 'Binding changed. The next collection uses it.' : 'Binding set back to automatic.'),
  })

  return { saveSources, bind }
}
