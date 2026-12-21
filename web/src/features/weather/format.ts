/**
 * How weather values and times are written. The API answers values already
 * in the preferred units, with the unit's symbol beside them (`units` maps of
 * forecast and history answers, `unit` of current values). A value that is
 * absent or null is unknown: it is written as an em dash, never as 0.
 */

import type { Preferences } from '@/lib/api/types'

/** What is shown for a value nobody measured or forecast. */
export const MISSING = '—'

/** isValue tells a real number from an unknown value (absent, null, NaN). */
export function isValue(v: number | null | undefined): v is number {
  return typeof v === 'number' && Number.isFinite(v)
}

/** Decimals by unit symbol: temperatures and speeds to a tenth, percentages whole. */
function decimalsFor(unit: string, v: number): number {
  switch (unit) {
    case '%':
    case '°':
    case 'hPa':
    case 'mmHg':
    case 'm':
    case 's':
    case 'µg/m³':
    case 'grains/m³':
    case 'W/m²':
      return 0
    case 'inHg':
      return 2
    case 'in':
      return Math.abs(v) < 1 ? 2 : 1
    case 'km':
    case 'mi':
      return Math.abs(v) < 10 ? 1 : 0
    case '':
      return Math.abs(v) < 10 ? 1 : 0
    default:
      return 1
  }
}

/** Units written without a space: 21.4°C, 70%, 180°. */
const TIGHT = new Set(['%', '°', '°C', '°F'])

export interface ValueOptions {
  /** Fixed decimals instead of the unit's own. */
  decimals?: number
  /** Leave the unit out (it is in the column header or axis). */
  bare?: boolean
  /** Write a + before positive numbers (biases and changes). */
  signed?: boolean
}

/** formatNumber writes a number with the decimals its unit deserves, or the dash. */
export function formatNumber(v: number | null | undefined, unit = '', o: ValueOptions = {}): string {
  if (!isValue(v)) return MISSING
  const d = o.decimals ?? decimalsFor(unit, v)
  // -0.0 would read as "−0".
  const rounded = Number(v.toFixed(d))
  const n = (Object.is(rounded, -0) ? 0 : rounded).toLocaleString('en-US', { minimumFractionDigits: d, maximumFractionDigits: d, useGrouping: Math.abs(rounded) >= 10_000 })
  const signed = o.signed && rounded > 0 ? `+${n}` : n
  return signed.replace(/^-/, '−')
}

/** formatValue writes a value with its unit: "21.4°C", "3.2 m/s", "0 mm", or "—" when unknown. */
export function formatValue(v: number | null | undefined, unit = '', o: ValueOptions = {}): string {
  const n = formatNumber(v, unit, o)
  if (n === MISSING || o.bare || !unit) return n
  return TIGHT.has(unit) ? `${n}${unit}` : `${n} ${unit}`
}

/** formatTemp writes a temperature the short way, "21°", as in forecasts. */
export function formatTemp(v: number | null | undefined): string {
  return isValue(v) ? `${formatNumber(v, '°', { decimals: 0 })}°` : MISSING
}

const COMPASS = ['N', 'NNE', 'NE', 'ENE', 'E', 'ESE', 'SE', 'SSE', 'S', 'SSW', 'SW', 'WSW', 'W', 'WNW', 'NW', 'NNW']

/** compass names the direction the wind comes from: 225 → "SW". */
export function compass(deg: number | null | undefined): string {
  if (!isValue(deg)) return MISSING
  return COMPASS[Math.round((((deg % 360) + 360) % 360) / 22.5) % 16]!
}

/** formatDistance writes metres as m or km. */
export function formatDistance(m: number | null | undefined): string {
  if (!isValue(m)) return MISSING
  return m < 1000 ? `${Math.round(m)} m` : `${formatNumber(m / 1000, 'km')} km`
}

/** formatSeconds writes a duration in hours and minutes: 8 h 12 min. */
export function formatSeconds(s: number | null | undefined): string {
  if (!isValue(s)) return MISSING
  const h = Math.floor(s / 3600)
  const m = Math.round((s % 3600) / 60)
  return h ? `${h} h ${String(m).padStart(2, '0')} min` : `${m} min`
}

// ---- Metrics ---------------------------------------------------------------------

/** Names of metrics for people. /api/v1/metrics has the rest; unknown keys are made readable. */
const METRIC_LABELS: Record<string, string> = {
  temperature: 'Temperature',
  apparent_temperature: 'Feels like',
  dew_point: 'Dew point',
  humidity: 'Humidity',
  pressure_msl: 'Pressure',
  surface_pressure: 'Surface pressure',
  cloud_cover: 'Cloud cover',
  visibility: 'Visibility',
  wind_speed: 'Wind speed',
  wind_gust: 'Wind gusts',
  wind_direction: 'Wind direction',
  precipitation: 'Precipitation',
  rain: 'Rain',
  snowfall: 'Snowfall',
  snow_depth: 'Snow depth',
  precipitation_probability: 'Rain probability',
  thunder_probability: 'Thunder probability',
  uv_index: 'UV index',
  sunshine_duration: 'Sunshine',
  solar_radiation: 'Solar radiation',
  is_day: 'Daylight',
  temperature_min: 'Low',
  temperature_max: 'High',
  temperature_mean: 'Mean temperature',
  apparent_temperature_min: 'Feels like, low',
  apparent_temperature_max: 'Feels like, high',
  precipitation_sum: 'Precipitation',
  rain_sum: 'Rain',
  snowfall_sum: 'Snowfall',
  precipitation_hours: 'Hours of precipitation',
  precipitation_probability_max: 'Rain probability',
  wind_speed_max: 'Max wind',
  wind_gust_max: 'Max gusts',
  wind_direction_dominant: 'Wind direction',
  uv_index_max: 'Max UV index',
  sunshine_duration_sum: 'Sunshine',
  daylight_duration: 'Daylight',
  humidity_mean: 'Mean humidity',
  pressure_mean: 'Mean pressure',
  european_aqi: 'European AQI',
  us_aqi: 'US AQI',
  pm2_5: 'PM2.5',
  pm10: 'PM10',
  nitrogen_dioxide: 'Nitrogen dioxide',
  ozone: 'Ozone',
  sulphur_dioxide: 'Sulphur dioxide',
  carbon_monoxide: 'Carbon monoxide',
  alder_pollen: 'Alder pollen',
  birch_pollen: 'Birch pollen',
  grass_pollen: 'Grass pollen',
  mugwort_pollen: 'Mugwort pollen',
  olive_pollen: 'Olive pollen',
  ragweed_pollen: 'Ragweed pollen',
}

/** metricLabel names a metric: precipitation_probability → "Rain probability". */
export function metricLabel(key: string): string {
  return METRIC_LABELS[key] ?? key.charAt(0).toUpperCase() + key.slice(1).replaceAll('_', ' ')
}

// ---- Provenance ------------------------------------------------------------------

const CLASSIFICATIONS: Record<string, { label: string; description: string }> = {
  observed: { label: 'Measured', description: 'Measured by a weather station' },
  modeled_current: { label: 'Modeled', description: "A weather model's estimate of now, not a measurement" },
  forecast: { label: 'Forecast', description: 'A forecast for this time' },
  nowcast: { label: 'Nowcast', description: 'A short-range extrapolation' },
  reanalysis: { label: 'Reanalysis', description: 'Modeled history (such as ERA5), not a measurement' },
  derived: { label: 'Derived', description: 'Computed by Cirrus from other values' },
  climate_normal: { label: 'Climate normal', description: 'A long-term average' },
}

export const classificationLabel = (c: string | undefined) => (c ? (CLASSIFICATIONS[c]?.label ?? c) : MISSING)
export const classificationDescription = (c: string | undefined) => (c ? (CLASSIFICATIONS[c]?.description ?? c) : '')
/** Only measured values are ground truth. */
export const isMeasured = (c: string | undefined) => c === 'observed'

const CAPABILITIES: Record<string, string> = {
  current_observation: 'Current observations',
  current_modeled: 'Current conditions (modeled)',
  hourly_forecast: 'Hourly forecast',
  daily_forecast: 'Daily forecast',
  minute_forecast: 'Minute forecast',
  precipitation_nowcast: 'Precipitation nowcast',
  historical_observations: 'Historical observations',
  historical_modeled: 'Historical (modeled)',
  historical_forecasts: 'Historical forecasts',
  weather_alerts: 'Weather warnings',
  air_quality: 'Air quality',
  pollen: 'Pollen',
  uv_index: 'UV index',
  climate_normals: 'Climate normals',
  weather_stations: 'Weather stations',
  location_search: 'Place search',
  reverse_geocoding: 'Reverse geocoding',
}

/** capabilityLabel names what a provider can give: hourly_forecast → "Hourly forecast". */
export const capabilityLabel = (c: string) => CAPABILITIES[c] ?? c.charAt(0).toUpperCase() + c.slice(1).replaceAll('_', ' ')

// ---- Times -----------------------------------------------------------------------

type Prefs = Pick<Preferences, 'time_format' | 'date_format'> | undefined

const parse = (v: string | number | Date | null | undefined): Date | undefined => {
  if (v === null || v === undefined || v === '') return undefined
  const d = new Date(v)
  return Number.isNaN(d.getTime()) || d.getUTCFullYear() <= 1 ? undefined : d
}

const cache = new Map<string, Intl.DateTimeFormat>()
function fmt(timeZone: string | undefined, o: Intl.DateTimeFormatOptions): Intl.DateTimeFormat {
  const key = JSON.stringify([timeZone, o])
  let f = cache.get(key)
  if (!f) {
    try {
      f = new Intl.DateTimeFormat('en-GB', { ...o, timeZone })
    } catch {
      // An unknown zone falls back to the browser's.
      f = new Intl.DateTimeFormat('en-GB', o)
    }
    cache.set(key, f)
  }
  return f
}

const hour12 = (p: Prefs) => p?.time_format === '12h'

/** formatClock is the time of day in a zone: 14:30, or 2:30 pm. */
export function formatClock(v: string | number | Date | null | undefined, timeZone?: string, p?: Prefs): string {
  const d = parse(v)
  if (!d) return MISSING
  return fmt(timeZone, { hour: hour12(p) ? 'numeric' : '2-digit', minute: '2-digit', hour12: hour12(p) }).format(d)
}

/** formatHour is a short hour label for axes and timelines: 14, or 2 pm. */
export function formatHour(v: string | number | Date | null | undefined, timeZone?: string, p?: Prefs): string {
  const d = parse(v)
  if (!d) return MISSING
  return hour12(p) ? fmt(timeZone, { hour: 'numeric', hour12: true }).format(d) : fmt(timeZone, { hour: '2-digit', hour12: false }).format(d)
}

/** formatWeekday is "Mon", or "Today" / "Tomorrow" relative to now in the zone. */
export function formatWeekday(date: string, timeZone?: string, now = new Date()): string {
  const today = localDate(now, timeZone)
  if (date === today) return 'Today'
  if (date === addDays(today, 1)) return 'Tomorrow'
  return fmt('UTC', { weekday: 'short' }).format(new Date(`${date}T12:00:00Z`))
}

/** formatLocalDate writes a local date (2026-03-12) in the configured format. */
export function formatLocalDate(date: string | undefined, p?: Prefs): string {
  if (!date || !/^\d{4}-\d{2}-\d{2}$/.test(date)) return date || MISSING
  const [y, m, d] = date.split('-')
  switch (p?.date_format) {
    case 'eu':
      return `${d}/${m}/${y}`
    case 'us':
      return `${m}/${d}/${y}`
    default:
      return date
  }
}

/** formatDayMonth is a short date such as "12 Mar" for axes and lists. */
export function formatDayMonth(date: string): string {
  return fmt('UTC', { day: 'numeric', month: 'short' }).format(new Date(`${date}T12:00:00Z`))
}

/** formatDateTimeIn writes a moment in a zone: "12 Mar, 14:30". */
export function formatDateTimeIn(v: string | number | Date | null | undefined, timeZone?: string, p?: Prefs): string {
  const d = parse(v)
  if (!d) return MISSING
  return fmt(timeZone, { day: 'numeric', month: 'short', hour: hour12(p) ? 'numeric' : '2-digit', minute: '2-digit', hour12: hour12(p) }).format(d)
}

/** localDate is the date (YYYY-MM-DD) of a moment in a zone. */
export function localDate(v: Date | string | number, timeZone?: string): string {
  const d = parse(v) ?? new Date()
  const parts = fmt(timeZone, { year: 'numeric', month: '2-digit', day: '2-digit' }).formatToParts(d)
  const get = (t: string) => parts.find((x) => x.type === t)?.value ?? ''
  return `${get('year')}-${get('month')}-${get('day')}`
}

/** addDays moves a local date by whole days. */
export function addDays(date: string, n: number): string {
  const d = new Date(`${date}T12:00:00Z`)
  d.setUTCDate(d.getUTCDate() + n)
  return d.toISOString().slice(0, 10)
}

/** daysBetween counts the dates from `from` to `to`, both included. */
export function daysBetween(from: string, to: string): number {
  return Math.round((Date.parse(`${to}T12:00:00Z`) - Date.parse(`${from}T12:00:00Z`)) / 86_400_000) + 1
}
