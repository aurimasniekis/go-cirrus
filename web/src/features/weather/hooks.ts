import { useQuery } from '@tanstack/react-query'
import { locationsQuery, preferencesQuery } from '@/lib/api/queries'
import type { Location } from '@/lib/api/types'

/** usePrefs is the display preferences: zone, formats, units and the default location. */
export function usePrefs() {
  return useQuery(preferencesQuery).data
}

/** defaultLocation is the one Settings → General names, else the first. */
export function defaultLocation(locations: readonly Location[] | undefined, slug: string | undefined): Location | undefined {
  if (!locations?.length) return undefined
  return locations.find((l) => l.slug === slug) ?? locations[0]
}

/** useLocations is the saved locations, in their order, with the default one. */
export function useLocations() {
  const q = useQuery(locationsQuery())
  const prefs = usePrefs()
  const list = q.data ? [...q.data].sort((a, b) => a.position - b.position || a.name.localeCompare(b.name)) : undefined
  return { ...q, data: list, primary: defaultLocation(list, prefs?.default_location), prefs }
}
