import * as React from 'react'
import { useQueries, useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Check } from 'lucide-react'
import { Card } from '@/components/ui/card'
import { ErrorState, Skeleton } from '@/components/ui/feedback'
import { Segmented } from '@/components/ui/segmented'
import { TimeChart } from '@/components/charts/TimeChart'
import { SERIES_COLORS, SWATCH, type ChartColor } from '@/components/charts/colors'
import { currentQuery, forecastQuery } from '@/lib/api/queries'
import type { Alert, Current, Forecast, Location, Preferences } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { setHomeLocations } from '@/lib/ui-store'
import { timeAxis } from '@/features/weather/chart'
import { ConditionIcon, conditionLabel, currentIsDay } from '@/features/weather/conditions'
import { METRIC_ICONS, WeatherIcon, WindArrow } from '@/features/weather/icons'
import { compass, formatTemp, formatValue, isValue, localDate, MISSING } from '@/features/weather/format'
import { Attribution } from '@/features/weather/providers'
import { FreshnessBadge } from '@/features/weather/status'
import { LocalTime } from '@/features/forecast/CurrentPanel'
import { unitOf } from '@/features/forecast/util'
import { alignHours, dayName, toggleSelection } from './side'

type Prefs = Pick<Preferences, 'time_format' | 'date_format'> | undefined

/** colorAt is a location's colour, the same in the chart, the picker and its column. */
const colorAt = (i: number): ChartColor => SERIES_COLORS[i % SERIES_COLORS.length] ?? 'chart-1'

const HOURS = 48
const DAYS = 5

type Metric = 'temperature' | 'precipitation' | 'precipitation_probability' | 'wind_speed'
const METRICS: { value: Metric; label: string; kind: 'line' | 'step' }[] = [
  { value: 'temperature', label: 'Temperature', kind: 'line' },
  { value: 'precipitation', label: 'Precipitation', kind: 'step' },
  { value: 'precipitation_probability', label: 'Rain chance', kind: 'line' },
  { value: 'wind_speed', label: 'Wind', kind: 'line' },
]

/**
 * SideBySide sets several locations next to each other: one chart of the
 * next two days with a line per location, then a column per location with
 * its conditions now, today and the next days. Each location keeps its own
 * sources; nothing is averaged across locations.
 */
export function SideBySide({ all, shown, prefs, warnings }: { all: readonly Location[]; shown: readonly Location[]; prefs: Prefs; warnings: readonly Alert[] }) {
  const forecasts = useQueries({ queries: shown.map((l) => forecastQuery(l.id, { hours: 240, days: 10 })) })
  const currents = useQueries({ queries: shown.map((l) => currentQuery(l.id)) })
  const sources = [...currents.flatMap((c) => c.data?.sources ?? []), ...forecasts.flatMap((f) => f.data?.considered ?? [])]
  return (
    <div className="flex flex-col gap-4">
      <LocationPicker all={all} shown={shown} />
      <CompareChart shown={shown} forecasts={forecasts} prefs={prefs} />
      <ul className="grid grid-cols-[repeat(auto-fit,minmax(min(100%,17rem),1fr))] gap-4" aria-label="Locations side by side">
        {shown.map((l, i) => (
          <li key={l.id} className="min-w-0">
            <LocationColumn location={l} index={i} prefs={prefs} warnings={warnings.filter((a) => (a.locations ?? []).some((x) => x.location === l.slug))} />
          </li>
        ))}
      </ul>
      <Attribution sources={sources} />
    </div>
  )
}

/** LocationPicker toggles which locations are shown; at least one always is. */
function LocationPicker({ all, shown }: { all: readonly Location[]; shown: readonly Location[] }) {
  return (
    <div role="group" aria-label="Locations shown side by side" className="flex flex-wrap items-center gap-1.5">
      <span className="mr-1 text-meta text-muted">Showing</span>
      {all.map((l) => {
        const on = shown.some((s) => s.id === l.id)
        const index = shown.findIndex((s) => s.id === l.id)
        return (
          <button
            key={l.id}
            type="button"
            aria-pressed={on}
            disabled={on && shown.length === 1}
            title={on && shown.length === 1 ? 'At least one location stays shown' : undefined}
            onClick={() => setHomeLocations(toggleSelection(shown, l.slug))}
            className={cn(
              'inline-flex min-h-7 items-center gap-1.5 rounded-full border px-2.5 text-[13px] transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-accent disabled:cursor-not-allowed',
              on ? 'border-strong bg-elevated text-primary' : 'border-subtle text-muted hover:text-primary',
            )}
          >
            {on ? <span className={cn('size-2 rounded-full', SWATCH[colorAt(index)])} aria-hidden="true" /> : <span className="size-2" aria-hidden="true" />}
            {l.name}
            {on && <Check className="size-3.5" aria-hidden="true" />}
          </button>
        )
      })}
    </div>
  )
}

/** CompareChart draws one metric of the next two days, a line per location. */
function CompareChart({ shown, forecasts, prefs }: { shown: readonly Location[]; forecasts: readonly { data?: Forecast; isPending: boolean }[]; prefs: Prefs }) {
  const [metric, setMetric] = React.useState<Metric>('temperature')
  const def = METRICS.find((m) => m.value === metric)!
  const data = forecasts.map((f) => f.data)
  const aligned = alignHours(data, metric, HOURS)
  const unit = data.map((f) => unitOf(f?.units, metric)).find(Boolean) ?? ''
  const zone = shown[0]?.timezone
  const zones = new Set(shown.map((l) => l.timezone))
  const axis = timeAxis(zone, prefs)
  const pending = forecasts.some((f) => f.isPending)
  const empty = aligned.values.every((row) => row.every((v) => v === null))
  return (
    <Card className="p-4">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-section text-primary">Next {HOURS} hours, side by side</h2>
        <Segmented label="Metric" size="sm" value={metric} onValueChange={setMetric} options={METRICS.map(({ value, label }) => ({ value, label }))} />
      </div>
      {pending ? (
        <Skeleton className="h-56" />
      ) : empty ? (
        <p className="py-10 text-center text-meta text-muted">No forecast of the shown locations has {def.label.toLowerCase()}.</p>
      ) : (
        <TimeChart
          label={`${def.label} for the next ${HOURS} hours at ${shown.map((l) => l.name).join(', ')}`}
          times={aligned.times}
          series={shown.map((l, i) => ({
            label: l.name,
            values: aligned.values[i] ?? [],
            color: colorAt(i),
            kind: def.kind,
            format: (v) => formatValue(v, unit),
            note: data[i]?.source?.provider_name || data[i]?.source?.provider || undefined,
          }))}
          unit={unit}
          yMin={metric === 'temperature' ? undefined : 0}
          yMax={metric === 'precipitation_probability' ? 100 : undefined}
          height={240}
          showNow
          formatValue={(v) => formatValue(v, unit)}
          {...axis}
        />
      )}
      <p className="mt-2 text-micro text-muted">
        Each line is that location's own forecast, from its preferred source; nothing is averaged.
        {zones.size > 1 && zone && ` Times are in ${zone}.`}
      </p>
    </Card>
  )
}

/** LocationColumn is one location in brief: now, today and the next days. */
function LocationColumn({ location: l, index, prefs, warnings }: { location: Location; index: number; prefs: Prefs; warnings: readonly Alert[] }) {
  const current = useQuery(currentQuery(l.id))
  const forecast = useQuery(forecastQuery(l.id, { hours: 240, days: 10 }))
  const today = localDate(new Date(), l.timezone)
  const days = (forecast.data?.daily ?? []).filter((d) => d.date >= today).slice(0, DAYS)
  const color = colorAt(index)
  return (
    <Card className="flex h-full flex-col gap-3 p-4">
      <header className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <h2 className="flex items-center gap-2 text-section text-primary">
            <span className={cn('size-2.5 shrink-0 rounded-full', SWATCH[color])} aria-hidden="true" />
            <Link to="/locations/$id" params={{ id: l.slug }} className="truncate hover:text-accent-fg">
              {l.name}
            </Link>
          </h2>
          <LocalTime timeZone={l.timezone} prefs={prefs} className="text-meta text-muted tabular" />
        </div>
        {warnings.length > 0 && (
          <Link to="/locations/$id" params={{ id: l.slug }} className="shrink-0 rounded-full bg-warning-soft px-2 py-0.5 text-meta text-warning-fg hover:underline">
            {warnings.length} {warnings.length === 1 ? 'warning' : 'warnings'}
          </Link>
        )}
      </header>
      {current.isPending ? (
        <Skeleton className="h-28" />
      ) : current.isError ? (
        <ErrorState title="The current conditions could not be loaded" error={current.error} onRetry={() => void current.refetch()} />
      ) : (
        <Now current={current.data} />
      )}
      {forecast.isPending ? (
        <Skeleton className="h-36" />
      ) : forecast.isError ? (
        <ErrorState title="The forecast could not be loaded" error={forecast.error} onRetry={() => void forecast.refetch()} />
      ) : (
        <table className="w-full table-fixed text-[13px] whitespace-nowrap">
          <caption className="sr-only">Next {DAYS} days at {l.name}</caption>
          <thead className="sr-only">
            <tr>
              <th scope="col">Day</th>
              <th scope="col">Weather</th>
              <th scope="col">Low and high</th>
              <th scope="col">Precipitation</th>
            </tr>
          </thead>
          <colgroup>
            <col />
            <col className="w-7" />
            <col className="w-16" />
            <col className="w-24" />
          </colgroup>
          <tbody className="divide-y divide-subtle">
            {days.map((d) => {
              const sum = d.values.precipitation_sum
              const prob = d.values.precipitation_probability_max
              return (
                <tr key={d.date}>
                  <th scope="row" className="truncate py-1.5 pr-2 text-left font-normal text-secondary">
                    {dayName(d.date, today)}
                  </th>
                  <td className="py-1.5">
                    <ConditionIcon condition={d.condition} className="size-5" label />
                  </td>
                  <td className="py-1.5 text-right text-primary tabular">
                    <span className="text-muted">{formatTemp(d.values.temperature_min)}</span> / {formatTemp(d.values.temperature_max)}
                  </td>
                  <td className={cn('py-1.5 pl-2 text-right tabular', isValue(prob) && prob >= 50 ? 'text-chart-precip' : 'text-muted')}>
                    {formatValue(sum, unitOf(forecast.data?.units, 'precipitation_sum'))}
                    <span className="ml-1 inline-block w-8 text-micro">{isValue(prob) ? formatValue(prob, '%') : ''}</span>
                  </td>
                </tr>
              )
            })}
            {days.length === 0 && (
              <tr>
                <td colSpan={4} className="py-3 text-center text-meta text-muted">
                  No daily forecast yet
                </td>
              </tr>
            )}
          </tbody>
        </table>
      )}
    </Card>
  )
}

/** Now is the current conditions in brief, every value from its own source; a missing value shows as a dash. */
function Now({ current: c }: { current: Current }) {
  const v = (m: string) => c.values?.[m]
  const t = v('temperature')
  const feels = v('apparent_temperature')
  const wind = v('wind_speed')
  const gust = v('wind_gust')
  const dir = v('wind_direction')
  const hum = v('humidity')
  return (
    <div className="flex flex-col gap-2">
      <div className="flex items-center gap-3">
        <ConditionIcon condition={c.condition} isDay={currentIsDay(c)} className="size-11 shrink-0" />
        <div className="min-w-0">
          <p className="text-[28px] leading-none font-medium text-primary tabular">{t ? formatValue(t.value, t.unit, { decimals: 0 }) : MISSING}</p>
          <p className="truncate text-meta text-secondary">{c.condition_text || conditionLabel(c.condition)}</p>
        </div>
        <span className="ml-auto self-start">
          <FreshnessBadge freshness={c.freshness} quiet />
        </span>
      </div>
      <dl className="grid grid-cols-2 gap-x-3 gap-y-2 text-[13px] whitespace-nowrap">
        <Fact label="Feels like">{feels ? formatValue(feels.value, feels.unit, { decimals: 0 }) : MISSING}</Fact>
        <Fact label="Humidity" icon={METRIC_ICONS.humidity}>
          {hum ? formatValue(hum.value, hum.unit) : MISSING}
        </Fact>
        <Fact label="Wind">
          {dir && isValue(dir.value) && <WindArrow from={dir.value} className="size-4" />}
          {wind ? formatValue(wind.value, wind.unit) : MISSING}
          {dir && isValue(dir.value) && <span className="text-muted">{compass(dir.value)}</span>}
        </Fact>
        <Fact label="Gusts">{gust ? formatValue(gust.value, gust.unit) : MISSING}</Fact>
      </dl>
    </div>
  )
}

/** Fact is one labelled value of Now, the label above it so neither wraps in a narrow column. */
function Fact({ label, icon, children }: { label: string; icon?: string; children: React.ReactNode }) {
  return (
    <div className="min-w-0">
      <dt className="flex items-center gap-1 text-micro text-muted">
        {icon && <WeatherIcon name={icon} className="size-3.5" />}
        {label}
      </dt>
      <dd className="flex items-center gap-1 text-primary tabular">{children}</dd>
    </div>
  )
}
