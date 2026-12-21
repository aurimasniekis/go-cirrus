import type { ForecastPoint, Preferences, SunTimes } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { conditionLabel, ConditionIcon, isDayAt } from '@/features/weather/conditions'
import { METRIC_ICONS, WeatherIcon, WindArrow } from '@/features/weather/icons'
import { compass, formatHour, formatTemp, formatValue, isValue, localDate, formatDayMonth } from '@/features/weather/format'

/**
 * HourStrip is the hour-by-hour timeline: time, icon, temperature, rain
 * probability, precipitation when there is some, and wind. It scrolls
 * sideways; a new day starts with its date.
 */
export function HourStrip({
  points,
  units,
  timeZone,
  prefs,
  sun,
  label,
  className,
}: {
  points: readonly ForecastPoint[]
  units: Record<string, string>
  timeZone: string
  prefs?: Pick<Preferences, 'time_format' | 'date_format'>
  sun?: readonly SunTimes[]
  /** Accessible name of the timeline. */
  label: string
  className?: string
}) {
  let lastDate = ''
  return (
    // A scrolling region must take the focus so keyboard users can scroll it.
    // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex
    <div role="region" aria-label={label} tabIndex={0} className={cn('no-scrollbar -mx-1 relative overflow-x-auto rounded-md px-1 outline-none focus-visible:ring-[3px] focus-visible:ring-accent/25', className)}>
      <ol className="flex min-w-max">
        {points.map((p) => {
          const date = localDate(p.time, timeZone)
          const newDay = lastDate !== '' && date !== lastDate
          lastDate = date
          const v = p.values
          const precip = v.precipitation
          const dir = v.wind_direction
          const day = isValue(v.is_day) ? v.is_day > 0 : isDayAt(p.time, sun as SunTimes[] | undefined)
          return (
            <li key={p.time} className={cn('flex w-[52px] shrink-0 flex-col items-center gap-1 py-1.5 text-center', newDay && 'border-l border-subtle')}>
              <span className="text-micro text-muted tabular">{newDay ? formatDayMonth(date) : formatHour(p.time, timeZone, prefs)}</span>
              <ConditionIcon condition={p.condition} isDay={day} className="size-6" />
              <span className="sr-only">{conditionLabel(p.condition)}</span>
              <span className="text-[13px] font-medium text-primary tabular">{formatTemp(v.temperature)}</span>
              <span className={cn('flex items-center gap-0.5 text-micro font-normal tabular', isValue(v.precipitation_probability) && v.precipitation_probability >= 50 ? 'text-chart-precip' : 'text-muted')}>
                <WeatherIcon name={METRIC_ICONS.precipitation_probability} className="size-3.5" />
                <span className="sr-only">Rain probability</span>
                {formatValue(v.precipitation_probability, '%')}
              </span>
              <span className="h-3.5 text-micro font-normal text-secondary tabular">
                {isValue(precip) && precip > 0 ? (
                  <>
                    <span className="sr-only">Precipitation </span>
                    {formatValue(precip, units.precipitation ?? 'mm', { bare: true })}
                  </>
                ) : null}
              </span>
              <span className="flex items-center gap-0.5 text-micro font-normal text-muted tabular" title={isValue(dir) ? `Wind from ${compass(dir)}, blowing the way the arrow points` : undefined}>
                {isValue(dir) && <WindArrow from={dir} decorative className="size-3.5" />}
                <span className="sr-only">Wind {isValue(dir) ? `from ${compass(dir)}` : ''}</span>
                {formatValue(v.wind_speed, units.wind_speed ?? '', { bare: true, decimals: 0 })}
              </span>
            </li>
          )
        })}
      </ol>
    </div>
  )
}
