import * as React from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { requirePermission } from '@/lib/require'
import { LOCATION_TABS, LocationPage, type LocationTab } from '@/features/locations/LocationPage'

export const Route = createFileRoute('/_app/locations/$id')({
  validateSearch: (s: Record<string, unknown>): { tab?: LocationTab } => {
    const tab = LOCATION_TABS.find((t) => t === s.tab)
    return tab && tab !== 'overview' ? { tab } : {}
  },
  beforeLoad: requirePermission('weather:read'),
  component: Location,
})

function Location() {
  const { id } = Route.useParams()
  const { tab = 'overview' } = Route.useSearch()
  const navigate = Route.useNavigate()
  const onTab = React.useCallback((t: LocationTab) => void navigate({ search: (prev) => ({ ...prev, tab: t === 'overview' ? undefined : t }), replace: true }), [navigate])
  return <LocationPage id={id} tab={tab} onTab={onTab} />
}
