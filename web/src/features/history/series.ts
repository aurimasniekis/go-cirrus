import type { HistoryRow } from '@/lib/api/types'
import { addDays } from '@/features/weather/format'
import { dayTime } from '@/features/weather/chart'

/**
 * History rows carry their provider and classification. Measured values and
 * modeled ones (reanalysis, a model's "now") are never mixed into one line:
 * each provider and classification is a series of its own, aligned on one
 * time grid where a missing value stays null.
 */

export interface Group {
  key: string
  provider: string
  classification: string
  rows: HistoryRow[]
}

export const groupKey = (r: Pick<HistoryRow, 'provider' | 'classification'>) => `${r.provider}|${r.classification}`

/** groupRows splits rows by provider and classification; measured groups first. */
export function groupRows(rows: readonly HistoryRow[]): Group[] {
  const m = new Map<string, Group>()
  for (const r of rows) {
    const k = groupKey(r)
    let g = m.get(k)
    if (!g) m.set(k, (g = { key: k, provider: r.provider, classification: r.classification, rows: [] }))
    g.rows.push(r)
  }
  return [...m.values()].sort((a, b) => Number(b.classification === 'observed') - Number(a.classification === 'observed') || a.key.localeCompare(b.key))
}

/** rowTime is when a row is valid: its time (hourly) or its date's noon (daily). */
export function rowTime(r: HistoryRow): number {
  if (r.time) return Date.parse(r.time)
  return r.date ? dayTime(r.date) : Number.NaN
}

const HOUR = 3_600_000

/**
 * timeGrid is every time a chart has a slot for: each date of the period
 * (daily), or each hour between the first and last row (hourly), so that a
 * missing day or hour is a gap and never joined across.
 */
export function timeGrid(rows: readonly HistoryRow[], resolution: 'hourly' | 'daily', period?: { from: string; to: string }): number[] {
  if (resolution === 'daily') {
    const dates = rows.map((r) => r.date).filter((d): d is string => !!d)
    const from = period?.from ?? dates.reduce((a, b) => (a < b ? a : b), dates[0] ?? '')
    const to = period?.to ?? dates.reduce((a, b) => (a > b ? a : b), dates[0] ?? '')
    if (!from || !to) return []
    const out: number[] = []
    for (let d = from; d <= to && out.length < 40_000; d = addDays(d, 1)) out.push(dayTime(d))
    return out
  }
  const times = rows.map(rowTime).filter(Number.isFinite)
  if (times.length === 0) return []
  const lo = Math.min(...times)
  const hi = Math.max(...times)
  const out: number[] = []
  for (let t = lo; t <= hi && out.length < 20_000; t += HOUR) out.push(t)
  // Times that are not on the hour (rare) still get a slot.
  const extra = times.filter((t) => (t - lo) % HOUR !== 0)
  return extra.length ? [...new Set([...out, ...extra])].sort((a, b) => a - b) : out
}

/** align puts a group's values of a metric on the grid; null where the group has no value. */
export function align(grid: readonly number[], rows: readonly HistoryRow[], metric: string): (number | null)[] {
  const at = new Map<number, number>()
  for (const r of rows) {
    const v = r.values[metric]
    if (typeof v === 'number' && Number.isFinite(v)) at.set(rowTime(r), v)
  }
  return grid.map((t) => at.get(t) ?? null)
}

/** hasMetric tells whether any row has a value of the metric. */
export const hasMetric = (rows: readonly HistoryRow[], metric: string) => rows.some((r) => typeof r.values[metric] === 'number')

/** conditionCounts counts how often each condition occurs, most frequent first. */
export function conditionCounts(rows: readonly HistoryRow[]): { condition: string; count: number }[] {
  const m = new Map<string, number>()
  for (const r of rows) if (r.condition) m.set(r.condition, (m.get(r.condition) ?? 0) + 1)
  return [...m.entries()].map(([condition, count]) => ({ condition, count })).sort((a, b) => b.count - a.count || a.condition.localeCompare(b.condition))
}
