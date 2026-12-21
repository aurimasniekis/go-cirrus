import type { Comparison, Forecast, ForecastPoint } from '@/lib/api/types'
import { isValue } from '@/features/weather/format'

/** Metrics the comparison offers: hourly ones of every provider. */
export const COMPARE_METRICS = [
  { value: 'temperature', label: 'Temperature' },
  { value: 'apparent_temperature', label: 'Feels like' },
  { value: 'precipitation_probability', label: 'Rain probability' },
  { value: 'precipitation', label: 'Precipitation' },
  { value: 'wind_speed', label: 'Wind speed' },
  { value: 'wind_gust', label: 'Wind gusts' },
  { value: 'humidity', label: 'Humidity' },
  { value: 'pressure_msl', label: 'Pressure' },
] as const

export type CompareMetric = (typeof COMPARE_METRICS)[number]['value']

export const COMPARE_HOURS = [24, 48, 72, 120, 168, 240] as const

/** The daily metrics that summarise an hourly one, for the daily comparison. */
export const DAILY_OF: Record<CompareMetric, { key: string; label: string }[]> = {
  temperature: [
    { key: 'temperature_min', label: 'Low' },
    { key: 'temperature_max', label: 'High' },
  ],
  apparent_temperature: [
    { key: 'apparent_temperature_min', label: 'Low' },
    { key: 'apparent_temperature_max', label: 'High' },
  ],
  precipitation_probability: [{ key: 'precipitation_probability_max', label: 'Max' }],
  precipitation: [{ key: 'precipitation_sum', label: 'Total' }],
  wind_speed: [{ key: 'wind_speed_max', label: 'Max' }],
  wind_gust: [{ key: 'wind_gust_max', label: 'Max' }],
  humidity: [{ key: 'humidity_mean', label: 'Mean' }],
  pressure_msl: [{ key: 'pressure_mean', label: 'Mean' }],
}

/**
 * How far apart forecasts must be before the difference is material, in the
 * unit the answer uses. Temperatures by 3 degrees (Fahrenheit scaled),
 * probabilities by 30 points, and so on; the spread is a disagreement, not an
 * error of either.
 */
export function disagreementThreshold(metric: string, unit: string): number {
  switch (metric) {
    case 'temperature':
    case 'apparent_temperature':
      return unit === '°F' ? 5 : 3
    case 'precipitation_probability':
    case 'humidity':
      return 30
    case 'precipitation':
      return unit === 'in' ? 0.08 : 2
    case 'wind_speed':
    case 'wind_gust':
      return unit === 'km/h' ? 18 : unit === 'mph' ? 11 : unit === 'kn' ? 10 : 5
    case 'pressure_msl':
      return unit === 'inHg' ? 0.15 : unit === 'mmHg' ? 4 : 5
    default:
      return Number.POSITIVE_INFINITY
  }
}

/** Range of the y axis of a metric: probabilities 0–100, amounts from 0. */
export function axisOf(metric: string): { yMin?: number; yMax?: number; yMinSpan?: number } {
  if (metric === 'precipitation_probability' || metric === 'humidity') return { yMin: 0, yMax: 100 }
  if (metric === 'precipitation') return { yMin: 0, yMinSpan: 1 }
  if (metric === 'wind_speed' || metric === 'wind_gust') return { yMin: 0, yMinSpan: 4 }
  if (metric === 'pressure_msl') return { yMinSpan: 10 }
  return { yMinSpan: 4 }
}

/** valuesOf picks one metric of every hour; unknown hours are null, so charts leave a gap. */
export function valuesOf(points: readonly ForecastPoint[], metric: string): (number | null)[] {
  return points.map((p) => (isValue(p.values[metric]) ? p.values[metric]! : null))
}

export const hasMetric = (points: readonly ForecastPoint[], metric: string) => points.some((p) => isValue(p.values[metric]))

/** supplementNote says which provider filled in a metric the answering source lacks: "from Open-Meteo". */
export function supplementNote(fc: Pick<Forecast, 'supplements'> | undefined, metric: string, daily = false): string | undefined {
  const s = (fc?.supplements ?? []).find((x) => x.metric === metric && !!x.daily === daily)
  return s ? `from ${s.source.provider_name || s.source.provider}` : undefined
}

/** comparisonTimes is the union of the hours of every series, in order. */
export function comparisonTimes(c: Comparison | undefined): number[] {
  const set = new Set<number>()
  for (const s of c?.series ?? []) for (const p of s.points ?? []) set.add(Date.parse(p.time))
  for (const sp of c?.spread ?? []) set.add(Date.parse(sp.time))
  return [...set].sort((a, b) => a - b)
}

/** seriesOn lines a series up on the given times; hours it lacks are null. */
export function seriesOn(times: readonly number[], points: readonly { time: string; value: number | null }[] | null | undefined): (number | null)[] {
  const by = new Map((points ?? []).map((p) => [Date.parse(p.time), p.value]))
  return times.map((t) => {
    const v = by.get(t)
    return isValue(v) ? v : null
  })
}
