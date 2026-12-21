import type { Forecast, ForecastPoint } from '@/lib/api/types'
import { isValue } from '@/features/weather/format'

/**
 * supplementOf names the provider a metric of a forecast came from when the
 * answering source lacked it (forecast.supplements), or undefined when the
 * answering source supplied it itself.
 */
export function supplementOf(fc: Pick<Forecast, 'supplements'> | undefined, metric: string, daily = false): string | undefined {
  const s = (fc?.supplements ?? []).find((x) => x.metric === metric && !!x.daily === daily)
  return s ? s.source.provider_name || s.source.provider : undefined
}

/** supplementNote is the legend note for a supplemented metric: "from Open-Meteo". */
export function supplementNote(fc: Pick<Forecast, 'supplements'> | undefined, metric: string, daily = false): string | undefined {
  const p = supplementOf(fc, metric, daily)
  return p ? `from ${p}` : undefined
}

/** valuesOf picks one metric of every hour; unknown hours are null, so charts leave a gap. */
export function valuesOf(points: readonly ForecastPoint[], metric: string): (number | null)[] {
  return points.map((p) => (isValue(p.values[metric]) ? p.values[metric]! : null))
}

/** hasMetric tells whether any hour carries the metric. */
export const hasMetric = (points: readonly ForecastPoint[], metric: string) => points.some((p) => isValue(p.values[metric]))

/** unitOf is the unit symbol of a metric in an answer, '' when unknown. */
export const unitOf = (units: Record<string, string> | undefined, metric: string) => units?.[metric] ?? ''

/** upcoming keeps the hours from the current one on, at most `hours` of them. */
export function upcoming(points: readonly ForecastPoint[] | null | undefined, hours: number, now = Date.now()): ForecastPoint[] {
  const from = now - 3600_000
  return (points ?? []).filter((p) => Date.parse(p.time) > from).slice(0, hours)
}
