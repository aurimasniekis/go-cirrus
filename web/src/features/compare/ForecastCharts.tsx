import * as React from 'react'
import { ChartLegend, TimeChart, type ChartSeries, type LegendItem } from '@/components/charts/TimeChart'
import { Badge } from '@/components/ui/badge'
import type { Forecast, ForecastDay, ForecastPoint, Preferences } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { timeAxis } from '@/features/weather/chart'
import { ConditionIcon, conditionLabel } from '@/features/weather/conditions'
import { compass, formatClock, formatDayMonth, formatSeconds, formatTemp, formatValue, formatWeekday, isValue, localDate, MISSING } from '@/features/weather/format'
import { hasMetric, supplementNote, valuesOf } from './data'

interface ChartDef {
  id: string
  title: string
  /** Metric whose unit the axis carries. */
  unitOf: string
  height: number
  yMin?: number
  yMax?: number
  yMinSpan?: number
  lines: { metric: string; label: string; color: ChartSeries['color']; kind?: ChartSeries['kind']; dashed?: boolean; fill?: ChartSeries['fill']; width?: number }[]
}

/** The hourly charts: one quantity each, so no axis is shared by incompatible values. */
const CHARTS: ChartDef[] = [
  {
    id: 'temp',
    title: 'Temperature',
    unitOf: 'temperature',
    height: 180,
    yMinSpan: 4,
    lines: [
      { metric: 'temperature', label: 'Temperature', color: 'chart-temp' },
      { metric: 'apparent_temperature', label: 'Feels like', color: 'text-muted', dashed: true, width: 1.5 },
    ],
  },
  { id: 'prob', title: 'Rain probability', unitOf: 'precipitation_probability', height: 110, yMin: 0, yMax: 100, lines: [{ metric: 'precipitation_probability', label: 'Rain probability', color: 'chart-prob' }] },
  {
    id: 'precip',
    title: 'Precipitation',
    unitOf: 'precipitation',
    height: 120,
    yMin: 0,
    yMinSpan: 1,
    lines: [{ metric: 'precipitation', label: 'Precipitation', color: 'chart-precip', kind: 'bars', fill: 'chart-precip-soft' }],
  },
  {
    id: 'wind',
    title: 'Wind',
    unitOf: 'wind_speed',
    height: 140,
    yMin: 0,
    yMinSpan: 4,
    lines: [
      { metric: 'wind_speed', label: 'Wind speed', color: 'chart-wind' },
      { metric: 'wind_gust', label: 'Gusts', color: 'chart-wind', dashed: true, width: 1.5 },
    ],
  },
]

/**
 * HourlyCharts draws an hourly forecast as a stack of charts sharing one time
 * cursor. A metric another provider filled in says so beside its name.
 */
export function HourlyCharts({ forecast, points, timeZone, prefs, syncKey }: { forecast: Forecast; points: ForecastPoint[]; timeZone: string; prefs: Preferences | undefined; syncKey: string }) {
  const times = React.useMemo(() => points.map((p) => Date.parse(p.time)), [points])
  const axis = timeAxis(timeZone, prefs)
  const units = forecast.units ?? {}
  return (
    <div className="flex flex-col gap-5">
      {CHARTS.map((c) => {
        const present = c.lines.filter((l) => hasMetric(points, l.metric))
        const missing = c.lines.filter((l) => !hasMetric(points, l.metric))
        const unit = units[c.unitOf] ?? ''
        const series: ChartSeries[] = present.map((l) => ({
          label: l.label,
          values: valuesOf(points, l.metric),
          color: l.color,
          kind: l.kind,
          dashed: l.dashed,
          fill: l.fill,
          width: l.width,
          note: supplementNote(forecast, l.metric),
          format: (v) => formatValue(v, units[l.metric] ?? unit),
        }))
        const legend: LegendItem[] = [
          ...present.map((l) => ({ label: l.label, color: l.color, dashed: l.dashed, note: supplementNote(forecast, l.metric) })),
          ...missing.map((l) => ({ label: l.label, color: l.color, dashed: l.dashed, note: 'not in this forecast', hidden: true })),
        ]
        return (
          <section key={c.id} aria-label={c.title}>
            <div className="mb-1 flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
              <h4 className="text-meta text-secondary">
                {c.title}
                {unit && <span className="font-normal text-muted"> · {unit}</span>}
              </h4>
              {(legend.length > 1 || legend.some((l) => l.note)) && <ChartLegend items={legend} />}
            </div>
            {present.length === 0 ? (
              <p className="rounded-md border border-dashed border-subtle px-3 py-4 text-center text-meta font-normal text-muted">This forecast has no {c.title.toLowerCase()}.</p>
            ) : (
              <TimeChart
                label={`${c.title}, hourly forecast`}
                times={times}
                series={series}
                unit={unit}
                height={c.height}
                yMin={c.yMin}
                yMax={c.yMax}
                yMinSpan={c.yMinSpan}
                formatValue={(v) => formatValue(v, unit)}
                syncKey={syncKey}
                showNow
                {...axis}
              />
            )}
          </section>
        )
      })}
    </div>
  )
}

/**
 * DailyTable is the multi-day forecast: conditions, the temperature range on
 * a common scale, rain and wind. Days Cirrus computed from hours say how much
 * of the day the hours cover.
 */
export function DailyTable({ forecast, days, timeZone, prefs, onSelectDay, selectedDay }: { forecast: Forecast; days: ForecastDay[]; timeZone: string; prefs: Preferences | undefined; onSelectDay?: (date: string) => void; selectedDay?: string }) {
  const units = forecast.units ?? {}
  const lows = days.map((d) => d.values.temperature_min).filter(isValue)
  const highs = days.map((d) => d.values.temperature_max).filter(isValue)
  const lo = Math.min(...lows, ...highs)
  const hi = Math.max(...lows, ...highs)
  const span = hi - lo || 1
  const probNote = supplementNote(forecast, 'precipitation_probability_max', true)
  return (
    // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- a scrolling region has to be reachable by keyboard
    <div role="region" aria-label="Daily forecast" tabIndex={0} className="relative overflow-x-auto rounded-lg border border-subtle bg-surface outline-none focus-visible:ring-[3px] focus-visible:ring-accent/25">
      <table className="w-full border-separate border-spacing-0 text-[13px]" aria-label="Daily forecast">
        <thead>
          <tr className="text-micro text-muted">
            <th scope="col" className="h-8 border-b border-subtle px-3 text-left">Day</th>
            <th scope="col" className="h-8 border-b border-subtle px-3 text-left">Conditions</th>
            <th scope="col" className="h-8 border-b border-subtle px-2 text-right">Low</th>
            <th scope="col" className="h-8 w-[22%] border-b border-subtle px-2 max-sm:hidden">
              <span className="sr-only">Temperature range</span>
            </th>
            <th scope="col" className="h-8 border-b border-subtle px-2 text-left">High</th>
            <th scope="col" className="h-8 border-b border-subtle px-3 text-right">
              Rain
              {probNote && <span className="block font-normal normal-case">{probNote}</span>}
            </th>
            <th scope="col" className="h-8 border-b border-subtle px-3 text-right max-md:hidden">Wind</th>
            <th scope="col" className="h-8 border-b border-subtle px-3 text-right max-lg:hidden">Sun</th>
          </tr>
        </thead>
        <tbody>
          {days.map((d) => {
            const min = d.values.temperature_min
            const max = d.values.temperature_max
            const left = isValue(min) ? ((min - lo) / span) * 100 : undefined
            const right = isValue(max) ? ((max - lo) / span) * 100 : undefined
            const selected = d.date === selectedDay
            return (
              <tr key={d.date} data-selected={selected || undefined} className="group data-selected:bg-accent-soft">
                <th scope="row" className="border-b border-subtle px-3 py-1.5 text-left font-medium text-primary group-last:border-b-0">
                  {onSelectDay ? (
                    <button type="button" onClick={() => onSelectDay(d.date)} aria-pressed={selected} className="rounded-xs text-left hover:underline">
                      {formatWeekday(d.date, timeZone)}
                      <span className="ml-1.5 font-normal text-muted">{formatDayMonth(d.date)}</span>
                    </button>
                  ) : (
                    <>
                      {formatWeekday(d.date, timeZone)}
                      <span className="ml-1.5 font-normal text-muted">{formatDayMonth(d.date)}</span>
                    </>
                  )}
                  {d.derived && d.coverage < 0.999 && (
                    <Badge className="ml-1.5" title="Computed by Cirrus from the hourly forecast, which covers only part of this day">
                      {Math.round(d.coverage * 100)}% of day
                    </Badge>
                  )}
                </th>
                <td className="border-b border-subtle px-3 py-1.5 text-secondary group-last:border-b-0">
                  <span className="flex items-center gap-2">
                    <ConditionIcon condition={d.condition} className="size-5" />
                    <span className="truncate">{d.condition ? conditionLabel(d.condition) : MISSING}</span>
                  </span>
                </td>
                <td className="border-b border-subtle px-2 py-1.5 text-right font-mono text-secondary tabular group-last:border-b-0">{formatTemp(min)}</td>
                <td className="border-b border-subtle px-2 py-1.5 group-last:border-b-0 max-sm:hidden" aria-hidden="true">
                  <div className="relative h-1.5 rounded-full bg-surface-hover">
                    {left !== undefined && right !== undefined && <div className="absolute inset-y-0 rounded-full bg-chart-temp" style={{ left: `${left}%`, width: `${Math.max(2, right - left)}%` }} />}
                  </div>
                </td>
                <td className="border-b border-subtle px-2 py-1.5 font-mono text-primary tabular group-last:border-b-0">{formatTemp(max)}</td>
                <td className="border-b border-subtle px-3 py-1.5 text-right font-mono whitespace-nowrap text-secondary tabular group-last:border-b-0">
                  <span className={cn(!isValue(d.values.precipitation_probability_max) && 'text-muted')}>{formatValue(d.values.precipitation_probability_max, '%')}</span>
                  <span className="ml-2 text-muted">{formatValue(d.values.precipitation_sum, units.precipitation_sum ?? 'mm')}</span>
                </td>
                <td className="border-b border-subtle px-3 py-1.5 text-right font-mono whitespace-nowrap text-secondary tabular group-last:border-b-0 max-md:hidden">
                  {formatValue(d.values.wind_speed_max, units.wind_speed_max ?? '')}
                  {isValue(d.values.wind_direction_dominant) && <span className="ml-1 text-muted">{compass(d.values.wind_direction_dominant)}</span>}
                  {isValue(d.values.wind_gust_max) && <span className="block text-micro text-muted">gusts {formatValue(d.values.wind_gust_max, units.wind_gust_max ?? '')}</span>}
                </td>
                <td className="border-b border-subtle px-3 py-1.5 text-right text-meta whitespace-nowrap text-muted tabular group-last:border-b-0 max-lg:hidden">
                  {d.sunrise ? `${formatClock(d.sunrise, timeZone, prefs)} – ${formatClock(d.sunset, timeZone, prefs)}` : MISSING}
                  {isValue(d.values.sunshine_duration_sum) && <span className="block">{formatSeconds(d.values.sunshine_duration_sum)} sun</span>}
                </td>
              </tr>
            )
          })}
        </tbody>
      </table>
    </div>
  )
}

/** pointsOfDay keeps the hours of one local date. */
export function pointsOfDay(points: readonly ForecastPoint[], date: string, timeZone: string): ForecastPoint[] {
  return points.filter((p) => localDate(p.time, timeZone) === date)
}
