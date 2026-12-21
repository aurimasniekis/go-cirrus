import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { Alert } from '@/lib/api/types'
import { TooltipProvider } from '@/components/ui/tooltip'
import { isExpandedByDefault, severityCounts, WarningsSummary } from './WarningsSummary'

vi.mock('@tanstack/react-router', () => ({ Link: ({ children }: { children: unknown }) => <span>{children as never}</span> }))
vi.mock('@/features/weather/hooks', () => ({ usePrefs: () => undefined }))

const alert = (id: string, severity: string, event = id) =>
  ({
    id,
    severity,
    event,
    headline: 'Headline ' + id,
    status: 'active',
    sent: '2026-12-21T10:00:00Z',
    expires: '2026-12-22T10:00:00Z',
    attribution: 'Warnings: EUMETNET – MeteoAlarm',
    notice: 'MeteoAlarm disclaimer',
    locations: [],
  }) as unknown as Alert

const renderIt = (alerts: Alert[]) =>
  render(
    <TooltipProvider>
      <WarningsSummary alerts={alerts} />
    </TooltipProvider>,
  )

describe('WarningsSummary', () => {
  it('expands severe and extreme, and folds the rest into a summary', () => {
    expect(['extreme', 'severe', 'moderate', 'minor', 'unknown'].map((s) => isExpandedByDefault({ severity: s as Alert['severity'] }))).toEqual([true, true, false, false, false])
    renderIt([alert('a', 'severe'), alert('b', 'moderate'), alert('c', 'minor'), alert('d', 'minor')])
    expect(screen.getByText('Headline a')).toBeInTheDocument()
    expect(screen.queryByText('Headline b')).not.toBeInTheDocument()
    const box = screen.getByRole('button', { name: /3 more warnings/ })
    expect(screen.queryByText('MeteoAlarm disclaimer')).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Show the full text/ }))
    expect(screen.getByText('MeteoAlarm disclaimer')).toBeInTheDocument()
    expect(box).toHaveAttribute('aria-expanded', 'false')
    expect(box).toHaveTextContent('1 moderate')
    expect(box).toHaveTextContent('2 minor')
  })

  it('keeps the attribution visible while collapsed, and opens rows into full cards', () => {
    renderIt([alert('b', 'moderate'), alert('c', 'minor')])
    expect(screen.getByText(/EUMETNET – MeteoAlarm/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /2 warnings/ }))
    expect(screen.getByRole('button', { name: /2 warnings/ })).toHaveAttribute('aria-expanded', 'true')
    const row = screen.getByRole('button', { name: /Moderate/ })
    expect(row).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByText('Headline b')).not.toBeInTheDocument()
    fireEvent.click(row)
    expect(row).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByText('Headline b')).toBeInTheDocument()
  })

  it('counts severities, most serious first', () => {
    expect(severityCounts([alert('a', 'minor'), alert('b', 'moderate'), alert('c', 'minor')])).toEqual([
      { severity: 'moderate', count: 1 },
      { severity: 'minor', count: 2 },
    ])
  })

  it('shows nothing without warnings', () => {
    const { container } = renderIt([])
    expect(container).toBeEmptyDOMElement()
  })
})
