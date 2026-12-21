import { describe, expect, it } from 'vitest'
import type { Forecast, Location } from '@/lib/api/types'
import { alignHours, dayName, homeSelection, toggleSelection } from './side'

const loc = (slug: string) => ({ id: `loc_${slug}`, slug, name: slug }) as Location
const list = ['home', 'cabin', 'office', 'gran', 'boat'].map(loc)

describe('homeSelection', () => {
  it('keeps the chosen locations in the order of the list', () => {
    expect(homeSelection(list, ['office', 'home']).map((l) => l.slug)).toEqual(['home', 'office'])
  })
  it('falls back to the first few when none chosen still exist', () => {
    expect(homeSelection(list, []).map((l) => l.slug)).toEqual(['home', 'cabin', 'office', 'gran'])
    expect(homeSelection(list, ['gone']).map((l) => l.slug)).toEqual(['home', 'cabin', 'office', 'gran'])
  })
})

describe('toggleSelection', () => {
  it('adds and removes, never leaving none', () => {
    const shown = [loc('home'), loc('cabin')]
    expect(toggleSelection(shown, 'office')).toEqual(['home', 'cabin', 'office'])
    expect(toggleSelection(shown, 'cabin')).toEqual(['home'])
    expect(toggleSelection([loc('home')], 'home')).toEqual(['home'])
  })
})

describe('alignHours', () => {
  const now = Date.parse('2026-12-21T10:30:00Z')
  const fc = (points: [string, number | undefined][]) =>
    ({ hourly: points.map(([time, v]) => ({ time, interval_seconds: 3600, values: v === undefined ? {} : { temperature: v } })) }) as unknown as Forecast

  it('sets forecasts on one axis by instant, leaving gaps for missing hours, never zero', () => {
    const a = fc([
      ['2026-12-21T11:00:00Z', 2],
      ['2026-12-21T12:00:00Z', 3],
      ['2026-12-21T13:00:00Z', undefined],
    ])
    const b = fc([
      ['2026-12-21T12:00:00Z', -1],
      ['2026-12-21T13:00:00Z', 0],
    ])
    const out = alignHours([a, b, undefined], 'temperature', 48, now)
    expect(out.times.map((t) => new Date(t).toISOString().slice(11, 13))).toEqual(['11', '12', '13'])
    expect(out.values).toEqual([
      [2, 3, null],
      [null, -1, 0],
      [null, null, null],
    ])
  })

  it('drops the past and keeps at most the asked hours of each forecast', () => {
    const a = fc([
      ['2026-12-21T08:00:00Z', 1],
      ['2026-12-21T11:00:00Z', 2],
      ['2026-12-21T12:00:00Z', 3],
    ])
    expect(alignHours([a], 'temperature', 1, now).values).toEqual([[2]])
  })
})

describe('dayName', () => {
  it('is Today, then weekdays, never Tomorrow', () => {
    expect(dayName('2026-12-21', '2026-12-21')).toBe('Today')
    expect(dayName('2026-12-22', '2026-12-21')).toBe(new Intl.DateTimeFormat(undefined, { weekday: 'short', timeZone: 'UTC' }).format(Date.UTC(2026, 11, 22, 12)))
  })
})
