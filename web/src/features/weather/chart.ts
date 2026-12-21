import type { Preferences } from '@/lib/api/types'
import { formatClock, formatDateTimeIn, formatDayMonth, formatHour, localDate } from './format'

type Prefs = Pick<Preferences, 'time_format' | 'date_format'> | undefined

/**
 * timeAxis gives a chart the writing of its times in a location's zone: ticks
 * are hours ("14"), with the date at midnight, or dates once the chart spans
 * more than three days.
 */
export function timeAxis(timeZone: string | undefined, prefs: Prefs) {
  return {
    formatTime: (ms: number) => formatDateTimeIn(ms, timeZone, prefs),
    formatTick: (ms: number, span: number) => {
      if (span > 3 * 86_400_000) return formatDayMonth(localDate(ms, timeZone))
      const clock = formatClock(ms, timeZone, prefs)
      if (clock === '00:00' || clock === '12:00 am') return formatDayMonth(localDate(ms, timeZone))
      return prefs?.time_format === '12h' ? formatHour(ms, timeZone, prefs) : clock
    },
  }
}

/** dateAxis is for daily values: ticks and tooltips are dates. */
export function dateAxis(timeZone: string | undefined) {
  return {
    formatTime: (ms: number) => formatDayMonth(localDate(ms, timeZone)),
    formatTick: (ms: number) => formatDayMonth(localDate(ms, timeZone)),
  }
}

/** dayTime is the time of a local date for charts of days: its noon in UTC, which falls on that date in every zone near Europe. */
export const dayTime = (date: string) => Date.parse(`${date}T12:00:00Z`)
