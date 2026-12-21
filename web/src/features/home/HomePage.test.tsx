import { render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Alert, Location } from '@/lib/api/types'
import { activeAlertsQuery } from '@/lib/api/queries'
import { TooltipProvider } from '@/components/ui/tooltip'
import { HomePage } from './HomePage'

const state = vi.hoisted(() => ({ alerts: [] as unknown[], locations: [] as unknown[] }))

// Only the warnings section is under test: the data hooks answer from `state`
// and the panels around it are stubbed.
vi.mock('@tanstack/react-query', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-query')>()),
  useQuery: (q: unknown) => (q === activeAlertsQuery ? { data: state.alerts, isPending: false } : { isPending: true }),
}))
vi.mock('@tanstack/react-router', () => ({ Link: ({ children }: { children: unknown }) => <span>{children as never}</span> }))
vi.mock('@/features/weather/hooks', () => ({
  useLocations: () => ({ isPending: false, isError: false, data: state.locations, primary: state.locations[0], prefs: undefined }),
}))
vi.mock('@/features/weather/AlertCard', () => ({
  sortAlerts: (a: unknown[]) => a,
  AlertCard: ({ alert }: { alert: Alert }) => <li>{alert.headline}</li>,
}))
vi.mock('@/features/weather/LocationSelect', () => ({ LocationSelect: () => null }))
vi.mock('@/features/forecast/CurrentPanel', () => ({ CurrentPanel: () => null, LocalTime: () => null }))
vi.mock('@/features/locations/NearbyCard', () => ({ NearbyCard: () => null }))
vi.mock('@/features/locations/LocationsList', () => ({ CollectionHealth: () => null }))
vi.mock('@/features/locations/model', () => ({ useLocationStatus: () => () => ({ warnings: [] }) }))
vi.mock('./OpsHealth', () => ({ OpsHealth: () => null }))
vi.mock('./SideBySide', () => ({ SideBySide: () => null }))
vi.mock('@/lib/session', () => ({ useCan: () => false }))

const loc = (slug: string, name: string) => ({ id: slug, slug, name, timezone: 'UTC', country: '' }) as unknown as Location
const alert = (id: string, headline: string, ...slugs: string[]) =>
  ({ id, headline, severity: 'severe', locations: slugs.map((s) => ({ location: s })) }) as unknown as Alert

const renderHome = () =>
  render(
    <TooltipProvider>
      <HomePage location="kaunas" onLocation={() => {}} />
    </TooltipProvider>,
  )

describe('HomePage warnings', () => {
  beforeEach(() => {
    state.locations = [loc('kaunas', 'Kaunas'), loc('munich', 'Munich')]
  })

  it('shows no "Warnings in force" section when the location has none', () => {
    state.alerts = [alert('a1', 'Frost in Bavaria', 'munich')]
    renderHome()
    expect(screen.queryByText('Warnings in force')).not.toBeInTheDocument()
    expect(screen.queryByText('Frost in Bavaria')).not.toBeInTheDocument()
  })

  it("lists only the chosen location's own warnings, not other locations'", () => {
    state.alerts = [alert('a1', 'Frost in Bavaria', 'munich'), alert('a2', 'Fog in Kaunas county', 'kaunas')]
    renderHome()
    expect(screen.getByText('Warnings in force')).toBeInTheDocument()
    expect(screen.getByText('Fog in Kaunas county')).toBeInTheDocument()
    expect(screen.queryByText('Frost in Bavaria')).not.toBeInTheDocument()
  })
})
