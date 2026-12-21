import { addCollection, Icon } from '@iconify/react'
import { cn } from '@/lib/utils'
import WI from './wi-icons.gen.json'

/**
 * Weather icons come from Weather Icons by Erik Flowers (Iconify set "wi",
 * OFL-1.1), bundled: only the icons named in this file are in
 * wi-icons.gen.json (`pnpm run gen:weather-icons`), and nothing is fetched
 * from the Iconify API. Generic interface icons stay lucide.
 */
addCollection(WI)

/** The icon of each condition code, by day and by night. */
const CONDITION_ICONS: Record<string, { day: string; night?: string }> = {
  clear: { day: 'wi:day-sunny', night: 'wi:night-clear' },
  mostly_clear: { day: 'wi:day-sunny-overcast', night: 'wi:night-alt-partly-cloudy' },
  partly_cloudy: { day: 'wi:day-cloudy', night: 'wi:night-alt-cloudy' },
  cloudy: { day: 'wi:cloudy' },
  overcast: { day: 'wi:cloud' },
  fog: { day: 'wi:fog' },
  drizzle: { day: 'wi:sprinkle' },
  rain: { day: 'wi:rain' },
  heavy_rain: { day: 'wi:rain-wind' },
  freezing_rain: { day: 'wi:rain-mix' },
  sleet: { day: 'wi:sleet' },
  snow: { day: 'wi:snow' },
  heavy_snow: { day: 'wi:snow-wind' },
  thunderstorm: { day: 'wi:thunderstorm' },
  hail: { day: 'wi:hail' },
}

/** Icons of metrics and of the sun. */
export const METRIC_ICONS = {
  temperature: 'wi:thermometer',
  humidity: 'wi:humidity',
  pressure: 'wi:barometer',
  wind: 'wi:strong-wind',
  wind_direction: 'wi:wind-direction',
  precipitation: 'wi:raindrop',
  precipitation_probability: 'wi:umbrella',
  cold: 'wi:snowflake-cold',
  sunrise: 'wi:sunrise',
  sunset: 'wi:sunset',
  uv_index: 'wi:hot',
  air_quality: 'wi:dust',
  unknown: 'wi:na',
} as const

export type MetricIconName = keyof typeof METRIC_ICONS

/** conditionIconName is the Iconify name of a condition's icon; unknown and missing conditions get "n/a". */
export function conditionIconName(c: string | undefined, isDay = true): string {
  const i = c ? CONDITION_ICONS[c] : undefined
  if (!i) return METRIC_ICONS.unknown
  return isDay ? i.day : (i.night ?? i.day)
}

/**
 * WeatherIcon draws a bundled Weather Icons glyph. With `label` it is an image
 * of that name; without, it is decorative and hidden from assistive technology,
 * for use beside text that says the same.
 */
export function WeatherIcon({ name, label, className, rotate }: { name: string; label?: string; className?: string; rotate?: number }) {
  return (
    <Icon
      icon={name}
      ssr
      className={cn('size-5 shrink-0', className)}
      style={rotate ? { transform: `rotate(${rotate}deg)` } : undefined}
      role={label ? 'img' : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
    />
  )
}

/** compassPoint names a bearing in 16 points: 200 → "SSW". */
const POINTS = ['N', 'NNE', 'NE', 'ENE', 'E', 'ESE', 'SE', 'SSE', 'S', 'SSW', 'SW', 'WSW', 'W', 'WNW', 'NW', 'NNW']
const point = (deg: number) => POINTS[Math.round((((deg % 360) + 360) % 360) / 22.5) % 16]

/**
 * WindArrow points downwind. `from` is the meteorological direction, where
 * the wind comes from, so the arrow turns by from + 180°. The label says
 * which way it blows from, unless `decorative` (the text beside says so).
 */
export function WindArrow({ from, className, decorative }: { from: number; className?: string; decorative?: boolean }) {
  return (
    <WeatherIcon
      name={METRIC_ICONS.wind_direction}
      rotate={from + 180}
      label={decorative ? undefined : `Wind from ${point(from)} (${Math.round(from)}°)`}
      className={cn('size-4', className)}
    />
  )
}
