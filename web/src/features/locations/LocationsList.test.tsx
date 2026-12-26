import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { locationsQuery } from '@/lib/api/queries'
import type { Location } from '@/lib/api/types'
import { TooltipProvider } from '@/components/ui/tooltip'
import { LocationsPage } from './LocationsList'

vi.mock('@tanstack/react-router', () => ({ Link: ({ children }: { children: unknown }) => <span>{children as never}</span>, useNavigate: () => () => {} }))
vi.mock('@/lib/session', () => ({ useCan: () => true }))

const loc = (slug: string, name: string, removed?: boolean) =>
  ({ id: slug, slug, name, country: '', timezone: 'UTC', removed_at: removed ? '2026-12-20T10:00:00Z' : undefined }) as unknown as Location

// The API's removed=true includes the removed locations among the saved ones.
const renderRemoved = (locations: Location[]) => {
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity, retry: false } } })
  client.setQueryData(locationsQuery({ removed: true }).queryKey, locations)
  return render(
    <QueryClientProvider client={client}>
      <TooltipProvider>
        <LocationsPage search={{ removed: true }} onSearch={() => {}} />
      </TooltipProvider>
    </QueryClientProvider>,
  )
}

describe('Locations → Removed', () => {
  it('lists only the removed locations', () => {
    renderRemoved([loc('vilnius', 'Vilnius'), loc('oslo', 'Oslo', true), loc('lisbon', 'Lisbon')])
    expect(screen.getByText('Oslo')).toBeInTheDocument()
    expect(screen.queryByText('Vilnius')).not.toBeInTheDocument()
    expect(screen.queryByText('Lisbon')).not.toBeInTheDocument()
    expect(screen.getAllByRole('button', { name: /Restore/ })).toHaveLength(1)
  })

  it('shows the empty state when no location is removed', () => {
    renderRemoved([loc('vilnius', 'Vilnius')])
    expect(screen.getByText('No removed locations')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Delete history/ })).not.toBeInTheDocument()
  })
})
