import * as React from 'react'
import { ChartLegend, TimeChart, type ChartSeries, type LegendItem } from '@/components/charts/TimeChart'
import { Segmented } from '@/components/ui/segmented'
import type { Forecast, ForecastPoint, Preferences, SunTimes } from '@/lib/api/types'
import { timeAxis } from '@/features/weather/chart'
import { formatValue, metricLabel } from '@/features/weather/format'
import { Attribution } from '@/features/weather/providers'
import { HourStrip } from './HourStrip'
import { hasMetric, supplementNote, unitOf, upcoming, valuesOf } from './util'

export type HourlyChart = 'temperature' | 'rain' | 'wind'

interface Props {
  forecast: Forecast
  timeZone: string
  prefs?: Pick<Preferences, 'time_format' | 'date_format'>
  sun?: readonly SunTimes[]
  /** Hours from now; default 48. */
  hours?: number
  /** Only these hours (a day of the daily forecast); overrides `hours`. */
  points?: readonly ForecastPoint[]
  /** Leave out the hour-by-hour strip. */
  noStrip?: boolean
  /** Charts with the same key share their cursor. */
  syncKey?: string
  /** Leave out the attribution (the caller shows it once for several panels). */
  noAttribution?: boolean
}

/**
 * HourlyForecast is the next hours of a forecast: the hour strip and one
 * chart at a time for temperature, rain or wind. Quantities of different
 * units never share an axis: rain probability and the amount of rain are two
 * charts. A metric that another provider filled in says so in its legend.
 */
export function HourlyForecast({ forecast, timeZone, prefs, sun, hours = 48, points: only, noStrip, syncKey, noAttribution }: Props) {
  const [chart, setChart] = React.useState<HourlyChart>('temperature')
  const points = React.useMemo(() => (only ? [...only] : upcoming(forecast.hourly, hours)), [only, forecast.hourly, hours])
  const times = React.useMemo(() => points.map((p) => Date.parse(p.time)), [points])
  const units = forecast.units ?? {}
  const ax = timeAxis(timeZone, prefs)
  const key = syncKey ?? `hourly-${forecast.location.id}`

  if (points.length === 0) return <p className="py-6 text-center text-[13px] text-muted">No hourly forecast for this period.</p>

  const line = (metric: string, color: ChartSeries['color'], extra: Partial<ChartSeries> = {}): ChartSeries | null =>
    hasMetric(points, metric) ? { label: metricLabel(metric), values: valuesOf(points, metric), color, note: supplementNote(forecast, metric), ...extra } : null
  const legendOf = (series: (ChartSeries | null)[]): LegendItem[] =>
    series.filter((s): s is ChartSeries => !!s).map((s) => ({ label: s.label, color: s.color, note: s.note, dashed: s.dashed }))

  const tempUnit = unitOf(units, 'temperature')
  const temp = [line('temperature', 'chart-temp'), line('apparent_temperature', 'chart-temp', { dashed: true, width: 1.5 })]
  const prob = [line('precipitation_probability', 'chart-prob')]
  const precip = [line('precipitation', 'chart-precip', { kind: 'bars', fill: 'chart-precip-soft' })]
  const windUnit = unitOf(units, 'wind_speed')
  const wind = [line('wind_speed', 'chart-wind'), line('wind_gust', 'chart-wind', { dashed: true, width: 1.5 })]
  const clean = (s: (ChartSeries | null)[]) => s.filter((x): x is ChartSeries => !!x)

  return (
    <div className="flex flex-col gap-3">
      {!noStrip && (
        <div>
          <HourStrip points={points} units={units} timeZone={timeZone} prefs={prefs} sun={sun} label="Hour-by-hour forecast" />
          <p className="mt-1 text-micro font-normal text-muted">
            Rain probability in %, precipitation in {unitOf(units, 'precipitation') || 'mm'} (shown when above zero), wind in {windUnit || 'm/s'} with its direction.
          </p>
        </div>
      )}
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Segmented<HourlyChart>
          size="sm"
          label="Chart"
          value={chart}
          onValueChange={setChart}
          options={[
            { value: 'temperature', label: 'Temperature' },
            { value: 'rain', label: 'Rain' },
            { value: 'wind', label: 'Wind' },
          ]}
        />
        {chart === 'temperature' && <ChartLegend items={legendOf(temp)} />}
        {chart === 'rain' && <ChartLegend items={legendOf([...prob, ...precip])} />}
        {chart === 'wind' && <ChartLegend items={legendOf(wind)} />}
      </div>
      {chart === 'temperature' &&
        (clean(temp).length ? (
          <TimeChart label={`Temperature, next ${points.length} hours`} times={times} series={clean(temp)} unit={tempUnit} yMinSpan={4} formatValue={(v) => formatValue(v, tempUnit)} showNow syncKey={key} height={170} {...ax} />
        ) : (
          <NoData what="temperature" />
        ))}
      {chart === 'rain' && (
        <div className="flex flex-col gap-1">
          {clean(prob).length ? (
            <>
              <p className="text-micro text-muted">Rain probability</p>
              <TimeChart label={`Rain probability, next ${points.length} hours`} times={times} series={clean(prob)} unit="%" yMin={0} yMax={100} formatValue={(v) => formatValue(v, '%')} showNow syncKey={key} height={110} {...ax} />
            </>
          ) : (
            <NoData what="rain probability" />
          )}
          {clean(precip).length ? (
            <>
              <p className="text-micro text-muted">Precipitation ({unitOf(units, 'precipitation') || 'mm'} per hour)</p>
              <TimeChart
                label={`Precipitation, next ${points.length} hours`}
                times={times}
                series={clean(precip)}
                unit={unitOf(units, 'precipitation')}
                yMin={0}
                yMinSpan={unitOf(units, 'precipitation') === 'in' ? 0.05 : 1}
                formatValue={(v) => formatValue(v, unitOf(units, 'precipitation'))}
                showNow
                syncKey={key}
                height={110}
                {...ax}
              />
            </>
          ) : (
            <NoData what="precipitation" />
          )}
        </div>
      )}
      {chart === 'wind' &&
        (clean(wind).length ? (
          <TimeChart label={`Wind, next ${points.length} hours`} times={times} series={clean(wind)} unit={windUnit} yMin={0} yMinSpan={5} formatValue={(v) => formatValue(v, windUnit)} showNow syncKey={key} height={150} {...ax} />
        ) : (
          <NoData what="wind" />
        ))}
      {!noAttribution && <Attribution sources={forecastSources(forecast)} />}
    </div>
  )
}

function NoData({ what }: { what: string }) {
  return <p className="rounded-md border border-dashed border-subtle py-6 text-center text-[13px] text-muted">This forecast has no {what}.</p>
}

/** forecastSources are the sources whose data a forecast shows: the answering one and those that filled in metrics. */
export function forecastSources(fc: Forecast) {
  return [fc.source, ...(fc.considered ?? []).filter((s) => s.used), ...(fc.supplements ?? []).map((s) => ({ ...s.source, used: true }))]
}
