import { describe, expect, it } from 'vitest'
import type { HistoryRow } from '@/lib/api/types'
import { comparisonPeriods, defaultResolution, hourlyAllowed, missingRanges, resolveRange } from './range'
import { align, conditionCounts, groupRows, timeGrid } from './series'

describe('ranges', () => {
  it('ends presets today', () => {
    expect(resolveRange('7d', '2026-12-21')).toEqual({ from: '2026-12-15', to: '2026-12-21' })
    expect(resolveRange('24h', '2026-12-21')).toEqual({ from: '2026-12-20', to: '2026-12-21' })
    expect(resolveRange('1y', '2026-12-21').from).toBe('2025-12-22')
  })

  it('keeps custom dates in order and ignores bad ones', () => {
    expect(resolveRange('custom', '2026-12-21', '2026-12-10', '2026-12-01')).toEqual({ from: '2026-12-01', to: '2026-12-10' })
    expect(resolveRange('custom', '2026-12-21', 'nope', undefined)).toEqual({ from: '2026-12-15', to: '2026-12-21' })
  })

  it('chooses the resolution by length', () => {
    expect(defaultResolution({ from: '2026-12-15', to: '2026-12-21' })).toBe('hourly')
    expect(defaultResolution({ from: '2026-11-22', to: '2026-12-21' })).toBe('daily')
    expect(hourlyAllowed({ from: '2026-01-01', to: '2026-03-01' })).toBe(false)
  })

  it('makes comparison periods', () => {
    // 2026-12-21 is a Monday.
    expect(comparisonPeriods('week', '2026-12-23')).toMatchObject({ a: { from: '2026-12-21', to: '2026-12-23' }, b: { from: '2026-12-14', to: '2026-12-20' } })
    expect(comparisonPeriods('week', '2026-12-23', 'sunday').a.from).toBe('2026-12-20')
    expect(comparisonPeriods('month', '2026-03-05')).toMatchObject({ a: { from: '2026-03-01' }, b: { from: '2026-02-01', to: '2026-02-28' } })
    expect(comparisonPeriods('month', '2026-01-05').b).toMatchObject({ from: '2025-12-01', to: '2025-12-31' })
    expect(comparisonPeriods('custom', '2026-12-21', 'monday', { a1: '2026-12-11', a2: '2026-12-20' }).b).toMatchObject({ from: '2026-12-01', to: '2026-12-10' })
  })

  it('folds missing dates into runs', () => {
    expect(missingRanges(['2026-03-03', '2026-03-01', '2026-03-02', '2026-03-07'])).toEqual([
      { from: '2026-03-01', to: '2026-03-03' },
      { from: '2026-03-07', to: '2026-03-07' },
    ])
  })
})

const hour = (t: string, provider: string, classification: string, values: Record<string, number>): HistoryRow => ({ time: t, provider, classification, values })

describe('series', () => {
  const rows = [
    hour('2026-12-20T10:00:00Z', 'open-meteo', 'reanalysis', { temperature: 1 }),
    hour('2026-12-20T10:00:00Z', 'meteo-lt', 'observed', { temperature: 2, precipitation: 0 }),
    hour('2026-12-20T13:00:00Z', 'meteo-lt', 'observed', { temperature: 3 }),
  ]

  it('keeps measured and modeled apart, measured first', () => {
    expect(groupRows(rows).map((g) => g.key)).toEqual(['meteo-lt|observed', 'open-meteo|reanalysis'])
  })

  it('leaves missing hours as null gaps, never zero', () => {
    const grid = timeGrid(rows, 'hourly')
    expect(grid).toHaveLength(4)
    const [measured] = groupRows(rows)
    expect(align(grid, measured!.rows, 'temperature')).toEqual([2, null, null, 3])
    // A measured 0 stays 0; an absent value is null.
    expect(align(grid, measured!.rows, 'precipitation')).toEqual([0, null, null, null])
  })

  it('has a slot for every date of a daily period', () => {
    const daily: HistoryRow[] = [{ date: '2026-12-02', provider: 'meteo-lt', classification: 'observed', values: { temperature_max: 4 } }]
    const grid = timeGrid(daily, 'daily', { from: '2026-12-01', to: '2026-12-03' })
    expect(align(grid, daily, 'temperature_max')).toEqual([null, 4, null])
  })

  it('counts conditions', () => {
    expect(conditionCounts([{ ...rows[0]!, condition: 'rain' }, { ...rows[1]!, condition: 'rain' }, { ...rows[2]!, condition: 'fog' }])).toEqual([
      { condition: 'rain', count: 2 },
      { condition: 'fog', count: 1 },
    ])
  })
})
