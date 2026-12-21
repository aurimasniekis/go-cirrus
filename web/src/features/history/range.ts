import { addDays, daysBetween } from '@/features/weather/format'

/** Ranges of the History page; custom names its own from and to. */
export const RANGES = [
  { value: '24h', label: '24 hours', days: 2 },
  { value: '7d', label: '7 days', days: 7 },
  { value: '30d', label: '30 days', days: 30 },
  { value: '90d', label: '90 days', days: 90 },
  { value: '1y', label: '1 year', days: 365 },
  { value: 'custom', label: 'Custom', days: 0 },
] as const

export type RangePreset = (typeof RANGES)[number]['value']

/** Hourly answers cover at most this many days, so charts and tables stay readable. */
export const MAX_HOURLY_DAYS = 31

const DATE = /^\d{4}-\d{2}-\d{2}$/
export const isDate = (s: unknown): s is string => typeof s === 'string' && DATE.test(s) && !Number.isNaN(Date.parse(`${s}T00:00:00Z`))

export interface Period {
  from: string
  to: string
}

/**
 * resolveRange turns a preset into local dates, ending today. "24 hours"
 * covers yesterday and today, and the hours older than a day are cut from
 * what is shown. A custom range keeps its dates, in order.
 */
export function resolveRange(preset: RangePreset, today: string, from?: string, to?: string): Period {
  if (preset === 'custom') {
    const a = isDate(from) ? from : addDays(today, -6)
    const b = isDate(to) ? to : today
    return a <= b ? { from: a, to: b } : { from: b, to: a }
  }
  const days = RANGES.find((r) => r.value === preset)?.days ?? 7
  return { from: addDays(today, -(days - 1)), to: today }
}

/** defaultResolution is hourly for short periods, daily for long ones. */
export function defaultResolution(p: Period): 'hourly' | 'daily' {
  return daysBetween(p.from, p.to) <= 7 ? 'hourly' : 'daily'
}

/** hourlyAllowed says whether a period is short enough for hourly rows. */
export const hourlyAllowed = (p: Period) => daysBetween(p.from, p.to) <= MAX_HOURLY_DAYS

// ---- Period comparison -------------------------------------------------------------

export const COMPARISONS = [
  { value: 'week', label: 'This week vs last week' },
  { value: 'month', label: 'This month vs last month' },
  { value: 'year', label: 'This year vs last year' },
  { value: 'custom', label: 'Two custom periods' },
] as const

export type ComparisonPreset = (typeof COMPARISONS)[number]['value']

export interface PeriodPair {
  /** The recent period. */
  a: Period & { label: string }
  /** The one it is compared with. */
  b: Period & { label: string }
}

const WEEKDAY: Record<string, number> = { sunday: 0, monday: 1, saturday: 6 }

const dayOfWeek = (d: string) => new Date(`${d}T12:00:00Z`).getUTCDay()

function lastDayOfMonth(y: number, m: number): string {
  return new Date(Date.UTC(y, m, 0, 12)).toISOString().slice(0, 10)
}

/**
 * comparisonPeriods gives the two periods of a comparison. The current one
 * runs to today (it is incomplete); the earlier one is whole, so the summary
 * says how many days each covers.
 */
export function comparisonPeriods(preset: ComparisonPreset, today: string, weekStart = 'monday', custom?: Partial<Record<'a1' | 'a2' | 'b1' | 'b2', string>>): PeriodPair {
  const [y, m] = today.split('-').map(Number) as [number, number]
  switch (preset) {
    case 'week': {
      const back = (dayOfWeek(today) - (WEEKDAY[weekStart] ?? 1) + 7) % 7
      const start = addDays(today, -back)
      return { a: { from: start, to: today, label: 'This week' }, b: { from: addDays(start, -7), to: addDays(start, -1), label: 'Last week' } }
    }
    case 'month': {
      const start = `${today.slice(0, 7)}-01`
      const prev = m === 1 ? { y: y - 1, m: 12 } : { y, m: m - 1 }
      const pStart = `${prev.y}-${String(prev.m).padStart(2, '0')}-01`
      return { a: { from: start, to: today, label: 'This month' }, b: { from: pStart, to: lastDayOfMonth(prev.y, prev.m), label: 'Last month' } }
    }
    case 'year':
      return { a: { from: `${y}-01-01`, to: today, label: String(y) }, b: { from: `${y - 1}-01-01`, to: `${y - 1}-12-31`, label: String(y - 1) } }
    case 'custom': {
      const a = resolveRange('custom', today, custom?.a1, custom?.a2)
      const b = resolveRange('custom', addDays(a.from, -1), custom?.b1 ?? addDays(a.from, -daysBetween(a.from, a.to)), custom?.b2 ?? addDays(a.from, -1))
      return { a: { ...a, label: 'Period A' }, b: { ...b, label: 'Period B' } }
    }
  }
}

/** missingRanges folds a list of dates into runs: 1–3 Mar, 7 Mar. */
export function missingRanges(dates: readonly string[]): Period[] {
  const out: Period[] = []
  for (const d of [...dates].sort()) {
    const last = out.at(-1)
    if (last && addDays(last.to, 1) === d) last.to = d
    else out.push({ from: d, to: d })
  }
  return out
}
