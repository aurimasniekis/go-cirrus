import { cn } from '@/lib/utils'
import { conditionIconName, WeatherIcon } from './icons'

/** Cirrus's normalized weather conditions (internal/weather/condition.go), fair to severe. */
export const CONDITIONS = [
  'clear',
  'mostly_clear',
  'partly_cloudy',
  'cloudy',
  'overcast',
  'fog',
  'drizzle',
  'rain',
  'heavy_rain',
  'freezing_rain',
  'sleet',
  'snow',
  'heavy_snow',
  'thunderstorm',
  'hail',
  'unknown',
] as const

export type ConditionCode = (typeof CONDITIONS)[number]

const LABELS: Record<string, string> = {
  clear: 'Clear',
  mostly_clear: 'Mostly clear',
  partly_cloudy: 'Partly cloudy',
  cloudy: 'Cloudy',
  overcast: 'Overcast',
  fog: 'Fog',
  drizzle: 'Drizzle',
  rain: 'Rain',
  heavy_rain: 'Heavy rain',
  freezing_rain: 'Freezing rain',
  sleet: 'Sleet',
  snow: 'Snow',
  heavy_snow: 'Heavy snow',
  thunderstorm: 'Thunderstorm',
  hail: 'Hail',
  unknown: 'Unknown',
}

/** conditionLabel names a condition code: partly_cloudy → "Partly cloudy". */
export const conditionLabel = (c: string | undefined) => (c ? (LABELS[c] ?? c.replaceAll('_', ' ')) : 'Unknown')

/** Wet conditions: precipitation of some kind. */
export const isWet = (c: string | undefined) => ['drizzle', 'rain', 'heavy_rain', 'freezing_rain', 'sleet', 'snow', 'heavy_snow', 'thunderstorm', 'hail'].includes(c ?? '')

/** Tone of the icon: sun warm, precipitation blue, storms and the rest neutral. */
function toneOf(c: string | undefined, isDay: boolean): string {
  if ((c === 'clear' || c === 'mostly_clear' || c === 'partly_cloudy') && isDay) return 'text-chart-4'
  if (isWet(c)) return 'text-chart-precip'
  return 'text-secondary'
}

/**
 * ConditionIcon draws a weather condition. It is decorative beside a label
 * unless `label` is set, which makes it an image with that name.
 */
export function ConditionIcon({ condition, isDay = true, className, label }: { condition: string | undefined; isDay?: boolean; className?: string; label?: boolean }) {
  return <WeatherIcon name={conditionIconName(condition, isDay)} label={label ? conditionLabel(condition) : undefined} className={cn(toneOf(condition, isDay), className)} />
}

/** isDayAt tells day from night by sun times, for the icons of hours; without them, 06–20 local is day. */
export function isDayAt(time: string, sun: { sunrise?: string; sunset?: string; polar?: string }[] | undefined): boolean {
  const t = Date.parse(time)
  const known = (sun ?? []).filter((s) => s.sunrise && s.sunset)
  if (known.length === 0) {
    const h = new Date(time).getHours()
    return h >= 6 && h < 20
  }
  return known.some((s) => t >= Date.parse(s.sunrise!) && t < Date.parse(s.sunset!))
}

/** currentIsDay is whether current conditions are by day: the server's is_day, else its is_day value, else day. */
export function currentIsDay(c: { is_day?: boolean; values?: Record<string, { value?: number | null } | undefined> } | undefined): boolean {
  if (typeof c?.is_day === 'boolean') return c.is_day
  const v = c?.values?.is_day?.value
  return typeof v === 'number' ? v > 0 : true
}
