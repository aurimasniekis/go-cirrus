import type { Forecast, Location } from '@/lib/api/types'
import { upcoming } from '@/features/forecast/util'

/** How many locations Home sets side by side when none were chosen. */
export const DEFAULT_SIDE = 4

/**
 * homeSelection is the locations Home sets side by side, in the order of the
 * list: the chosen ones that still exist, or the first few when none do.
 */
export function homeSelection(list: readonly Location[], chosen: readonly string[], fallback = DEFAULT_SIDE): Location[] {
  const picked = list.filter((l) => chosen.includes(l.slug))
  return picked.length > 0 ? picked : list.slice(0, fallback)
}

/** toggleSelection adds or removes a location, never leaving none. */
export function toggleSelection(current: readonly Location[], slug: string): string[] {
  const slugs = current.map((l) => l.slug)
  if (slugs.includes(slug)) return slugs.length > 1 ? slugs.filter((s) => s !== slug) : slugs
  return [...slugs, slug]
}

export interface Aligned {
  times: number[]
  /** One row per forecast, null where it has no value for that hour: a gap, never zero. */
  values: (number | null)[][]
}

/**
 * alignHours sets the next hours of several forecasts on one time axis, by
 * instant: hours one forecast lacks stay null in its row, and no value is
 * averaged or filled in from another forecast.
 */
export function alignHours(forecasts: readonly (Forecast | undefined)[], metric: string, hours: number, now = Date.now()): Aligned {
  const rows = forecasts.map((f) => new Map(upcoming(f?.hourly, hours, now).map((p) => [Date.parse(p.time), p.values?.[metric]])))
  const times = [...new Set(rows.flatMap((r) => [...r.keys()]))].sort((a, b) => a - b)
  return {
    times,
    values: rows.map((r) =>
      times.map((t) => {
        const v = r.get(t)
        return typeof v === 'number' && Number.isFinite(v) ? v : null
      }),
    ),
  }
}

/** dayName is "Today" or the short weekday of a local date: short enough for a narrow column. */
export function dayName(date: string, today: string): string {
  if (date === today) return 'Today'
  return new Intl.DateTimeFormat(undefined, { weekday: 'short', timeZone: 'UTC' }).format(new Date(`${date}T12:00:00Z`))
}
