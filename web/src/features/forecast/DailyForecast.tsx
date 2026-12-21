import * as React from 'react'
import { ChevronRight } from 'lucide-react'
import { Tooltip } from '@/components/ui/tooltip'
import type { Forecast, ForecastDay, Preferences, SunTimes } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { ConditionIcon, conditionLabel } from '@/features/weather/conditions'
import { formatDayMonth, formatTemp, formatValue, formatWeekday, isValue, localDate, MISSING } from '@/features/weather/format'
import { HourlyForecast } from './HourlyForecast'
import { supplementOf, unitOf } from './util'

/**
 * DailyForecast is the days ahead as a compact table: conditions, low and
 * high with a range bar on one scale for every day, rain and wind. A day
 * opens its hours below it.
 */
export function DailyForecast({ forecast, timeZone, prefs, sun, days = 10 }: { forecast: Forecast; timeZone: string; prefs?: Pick<Preferences, 'time_format' | 'date_format'>; sun?: readonly SunTimes[]; days?: number }) {
  const [open, setOpen] = React.useState<string>()
  const today = localDate(new Date(), timeZone)
  const list = (forecast.daily ?? []).filter((d) => d.date >= today).slice(0, days)
  const units = forecast.units ?? {}
  const lows = list.map((d) => d.values.temperature_min).filter(isValue)
  const highs = list.map((d) => d.values.temperature_max).filter(isValue)
  const lo = Math.min(...lows, ...highs)
  const hi = Math.max(...lows, ...highs)
  const probFrom = supplementOf(forecast, 'precipitation_probability_max', true)
  const id = React.useId()

  if (list.length === 0) return <p className="py-6 text-center text-[13px] text-muted">No daily forecast yet.</p>

  return (
    // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- a scrolling region has to be reachable by keyboard
    <div role="region" aria-label="Daily forecast" tabIndex={0} className="relative overflow-x-auto outline-none focus-visible:ring-[3px] focus-visible:ring-accent/25">
      <table aria-label="Daily forecast" className="w-full border-separate border-spacing-0 text-[13px]">
        <thead>
          <tr className="text-left text-micro text-muted">
            <th scope="col" className="h-7 px-2 font-medium">
              Day
            </th>
            <th scope="col" className="h-7 px-2 font-medium">
              Conditions
            </th>
            <th scope="col" className="h-7 px-2 text-right font-medium">
              Low
            </th>
            <th scope="col" className="hidden h-7 w-[28%] px-2 font-medium sm:table-cell">
              <span className="sr-only">Range</span>
            </th>
            <th scope="col" className="h-7 px-2 font-medium">
              High
            </th>
            <th scope="col" className="h-7 px-2 text-right font-medium">
              Rain{probFrom && <span className="font-normal"> ({probFrom})</span>}
            </th>
            <th scope="col" className="hidden h-7 px-2 text-right font-medium md:table-cell">
              Wind
            </th>
          </tr>
        </thead>
        <tbody>
          {list.map((d) => {
            const isOpen = open === d.date
            const hours = (forecast.hourly ?? []).filter((p) => localDate(p.time, timeZone) === d.date)
            return (
              <React.Fragment key={d.date}>
                <tr className={cn('group', isOpen && 'bg-surface-hover')}>
                  <th scope="row" className="border-t border-subtle px-2 py-1.5 text-left font-medium">
                    <button
                      type="button"
                      aria-expanded={isOpen}
                      aria-controls={`${id}-${d.date}`}
                      disabled={hours.length === 0}
                      onClick={() => setOpen(isOpen ? undefined : d.date)}
                      className="-mx-1 inline-flex items-center gap-1 rounded-xs px-1 text-primary hover:text-accent-fg disabled:text-secondary"
                      title={hours.length ? 'Show the hours of this day' : 'No hourly forecast for this day'}
                    >
                      <ChevronRight className={cn('size-3.5 text-muted transition-transform', isOpen && 'rotate-90', hours.length === 0 && 'invisible')} aria-hidden="true" />
                      {formatWeekday(d.date, timeZone)}
                      <span className="hidden font-normal text-muted sm:inline">{formatDayMonth(d.date)}</span>
                    </button>
                  </th>
                  <td className="border-t border-subtle px-2 py-1.5">
                    <span className="flex items-center gap-2">
                      <ConditionIcon condition={d.condition} className="size-6" />
                      <span className="truncate text-secondary">{d.condition ? conditionLabel(d.condition) : MISSING}</span>
                      <DayNotes day={d} />
                    </span>
                  </td>
                  <td className="border-t border-subtle px-2 py-1.5 text-right text-secondary tabular">{formatTemp(d.values.temperature_min)}</td>
                  <td className="hidden border-t border-subtle px-2 py-1.5 sm:table-cell">
                    <RangeBar low={d.values.temperature_min} high={d.values.temperature_max} min={lo} max={hi} />
                  </td>
                  <td className="border-t border-subtle px-2 py-1.5 font-medium text-primary tabular">{formatTemp(d.values.temperature_max)}</td>
                  <td className="border-t border-subtle px-2 py-1.5 text-right tabular whitespace-nowrap">
                    <span className={cn(isValue(d.values.precipitation_probability_max) && d.values.precipitation_probability_max >= 50 ? 'text-chart-precip' : 'text-secondary')}>
                      {formatValue(d.values.precipitation_probability_max, '%')}
                    </span>
                    {isValue(d.values.precipitation_sum) && d.values.precipitation_sum > 0 && (
                      <span className="ml-1.5 text-muted">{formatValue(d.values.precipitation_sum, unitOf(units, 'precipitation_sum'))}</span>
                    )}
                  </td>
                  <td className="hidden border-t border-subtle px-2 py-1.5 text-right text-secondary tabular md:table-cell whitespace-nowrap">
                    {formatValue(d.values.wind_speed_max, unitOf(units, 'wind_speed_max'))}
                    {isValue(d.values.wind_gust_max) && <span className="ml-1 text-muted">({formatValue(d.values.wind_gust_max, unitOf(units, 'wind_gust_max'), { bare: true })})</span>}
                  </td>
                </tr>
                {isOpen && (
                  <tr id={`${id}-${d.date}`}>
                    <td colSpan={7} className="border-t border-subtle bg-canvas/40 px-2 py-3">
                      <HourlyForecast forecast={forecast} points={hours} timeZone={timeZone} prefs={prefs} sun={sun} syncKey={`day-${d.date}`} noAttribution />
                    </td>
                  </tr>
                )}
              </React.Fragment>
            )
          })}
        </tbody>
      </table>
      <p className="mt-1.5 text-micro font-normal text-muted">Wind: highest speed, gusts in brackets. Rain: highest probability and the day’s total.</p>
    </div>
  )
}

/** DayNotes marks days Cirrus computed from hours, and days the forecast covers only in part. */
function DayNotes({ day }: { day: ForecastDay }) {
  const notes: string[] = []
  if (day.derived) notes.push('Computed by Cirrus from the hourly forecast')
  if (day.coverage > 0 && day.coverage < 0.95) notes.push(`The forecast covers ${Math.round(day.coverage * 100)}% of this day`)
  if (notes.length === 0) return null
  return (
    <Tooltip content={notes.join('. ')}>
      <span className="rounded-xs px-1 text-micro text-muted ring-1 ring-subtle">
        {day.coverage > 0 && day.coverage < 0.95 ? 'partial' : 'derived'}
        <span className="sr-only">: {notes.join('. ')}</span>
      </span>
    </Tooltip>
  )
}

/** RangeBar places a day's low to high on the scale of every day shown. */
export function RangeBar({ low, high, min, max }: { low?: number; high?: number; min: number; max: number }) {
  if (!isValue(low) || !isValue(high) || !Number.isFinite(min) || !Number.isFinite(max)) return <span className="block h-1.5 rounded-full bg-surface-hover" aria-hidden="true" />
  const span = Math.max(max - min, 1)
  const left = ((low - min) / span) * 100
  const width = Math.max(((high - low) / span) * 100, 2)
  return (
    <span aria-hidden="true" className="relative block h-1.5 rounded-full bg-surface-hover">
      <span className="absolute inset-y-0 rounded-full bg-gradient-to-r from-chart-cold to-chart-temp" style={{ left: `${left}%`, width: `${width}%` }} />
    </span>
  )
}
