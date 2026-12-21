import * as React from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { requirePermission } from '@/lib/require'
import { LocationsPage, type LocationsSearch } from '@/features/locations/LocationsList'

const text = (v: unknown) => (typeof v === 'string' && v.trim() ? v.trim() : undefined)
const flag = (v: unknown) => (v === true || v === 'true' || v === 1 ? true : undefined)

export const Route = createFileRoute('/_app/locations/')({
  validateSearch: (s: Record<string, unknown>): LocationsSearch => {
    const out: LocationsSearch = { q: text(s.q), sort: text(s.sort), removed: flag(s.removed), add: flag(s.add) }
    return Object.fromEntries(Object.entries(out).filter(([, v]) => v !== undefined))
  },
  beforeLoad: requirePermission('weather:read'),
  component: Locations,
})

function Locations() {
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  const onSearch = React.useCallback((s: Partial<LocationsSearch>) => void navigate({ search: (prev) => ({ ...prev, ...s }), replace: true }), [navigate])
  return <LocationsPage search={search} onSearch={onSearch} />
}
