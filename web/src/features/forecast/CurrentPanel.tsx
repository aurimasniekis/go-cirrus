import * as React from 'react'
import { Tooltip } from '@/components/ui/tooltip'
import type { Air, Current, ForecastDay, MetricValue, Preferences, Source, SunTimes } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { ConditionIcon, conditionLabel, currentIsDay } from '@/features/weather/conditions'
import { METRIC_ICONS, WeatherIcon, WindArrow } from '@/features/weather/icons'
import { classificationLabel, compass, formatClock, formatTemp, formatValue, isMeasured, isValue, metricLabel, MISSING } from '@/features/weather/format'
import { Attribution, sourceName } from '@/features/weather/providers'
import { ClassificationChip, FreshnessBadge, freshnessLabel } from '@/features/weather/status'

type Prefs = Pick<Preferences, 'time_format' | 'date_format'> | undefined

/** useClock re-renders every 30 s, for local times on screen. */
export function useClock(): number {
  const [now, setNow] = React.useState(() => Date.now())
  React.useEffect(() => {
    const t = setInterval(() => setNow(Date.now()), 30_000)
    return () => clearInterval(t)
  }, [])
  return now
}

/** LocalTime is the current date and time in a zone, kept current. */
export function LocalTime({ timeZone, prefs, className }: { timeZone: string; prefs?: Prefs; className?: string }) {
  const now = useClock()
  const day = new Intl.DateTimeFormat('en-GB', { weekday: 'short', day: 'numeric', month: 'short', timeZone }).format(now)
  return (
    <time dateTime={new Date(now).toISOString()} className={className}>
      {day}, {formatClock(now, timeZone, prefs)}
    </time>
  )
}

/** The metrics of the grid, in order; only those present are shown. */
const GRID = ['humidity', 'dew_point', 'wind_speed', 'wind_gust', 'pressure_msl', 'visibility', 'precipitation', 'cloud_cover', 'uv_index', 'snow_depth'] as const

/**
 * CurrentPanel is the weather now: the main value large, then a grid of the
 * other measurements, each with where it came from, and the sources behind
 * the answer. Only what is known is shown; nothing is padded with zeros.
 */
export function CurrentPanel({
  current,
  timeZone,
  prefs,
  today,
  sun,
  air,
  compact,
}: {
  current: Current
  timeZone: string
  prefs?: Prefs
  /** Today of the daily forecast, for the low and high. */
  today?: ForecastDay
  /** Today's sun times. */
  sun?: SunTimes
  air?: Air
  /** Fewer details, for narrow places. */
  compact?: boolean
}) {
  const v = current.values ?? {}
  const temp = v.temperature
  const feels = v.apparent_temperature
  const isDay = currentIsDay(current)
  const sources = current.sources ?? []
  const primary = sources.find((s) => s.used) ?? sources[0]
  const aqi = air?.current?.values?.european_aqi
  const unavailable = current.freshness === 'unavailable' || Object.keys(v).length === 0

  if (unavailable)
    return (
      <div className="py-6 text-center text-[13px] text-muted">
        No current conditions yet. They appear after the first collection{sources.length ? '' : ' from a provider that observes or models the current weather'}.
      </div>
    )

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-x-6 gap-y-3">
        <div className="flex items-center gap-3">
          <ConditionIcon condition={current.condition} isDay={isDay} className="size-14" />
          <div>
            <p className="flex items-baseline gap-1 text-[40px] leading-none font-semibold tracking-[-0.03em] text-primary tabular">
              {temp ? formatValue(temp.value, temp.unit, { decimals: 1 }) : MISSING}
            </p>
            <p className="mt-1 text-[13px] text-secondary">{current.condition_text || conditionLabel(current.condition)}</p>
          </div>
        </div>
        <dl className="grid grid-cols-[auto_auto] gap-x-3 gap-y-0.5 text-[13px]">
          {feels && (
            <>
              <dt className="text-muted">Feels like</dt>
              <dd className="text-primary tabular">{formatValue(feels.value, feels.unit)}</dd>
            </>
          )}
          {today && (
            <>
              <dt className="text-muted">Today</dt>
              <dd className="text-primary tabular">
                {formatTemp(today.values.temperature_min)} / {formatTemp(today.values.temperature_max)}
              </dd>
            </>
          )}
          <dt className="text-muted">{isMeasured(current.classification) ? 'Observed' : 'As of'}</dt>
          <dd className="flex items-center gap-1.5 text-primary tabular">
            {formatClock(current.time, timeZone, prefs)}
            <FreshnessBadge freshness={current.freshness} quiet />
          </dd>
        </dl>
        {primary && !compact && (
          <div className="flex min-w-0 flex-col gap-1 text-meta font-normal text-muted">
            <span className="truncate">{sourceName(primary)}</span>
            <ClassificationChip classification={current.classification} className="self-start" />
          </div>
        )}
      </div>

      <ul className={cn('grid gap-px overflow-hidden rounded-md border border-subtle bg-subtle', compact ? 'grid-cols-2 sm:grid-cols-3' : 'grid-cols-2 sm:grid-cols-3 lg:grid-cols-4')}>
        {GRID.filter((m) => v[m]).map((m) => (
          <MetricCell key={m} metric={m} value={v[m]!} sources={sources} timeZone={timeZone} prefs={prefs} extra={m === 'wind_speed' ? v.wind_direction : undefined} />
        ))}
        {isValue(aqi) && (
          <li className="flex flex-col gap-0.5 bg-surface px-3 py-2">
            <span className="text-micro text-muted">Air quality</span>
            <span className="text-[14px] font-medium text-primary tabular">
              {Math.round(aqi)} <span className="text-meta font-normal text-muted">EAQI · {aqiLabel(aqi)}</span>
            </span>
          </li>
        )}
        {sun && (sun.sunrise || sun.polar) && (
          <li className="flex flex-col gap-0.5 bg-surface px-3 py-2">
            <span className="text-micro text-muted">Sun</span>
            {sun.polar ? (
              <span className="text-[14px] font-medium text-primary">{sun.polar === 'day' ? 'Polar day' : 'Polar night'}</span>
            ) : (
              <span className="flex items-center gap-2 text-[14px] font-medium text-primary tabular">
                <span className="inline-flex items-center gap-1">
                  <WeatherIcon name={METRIC_ICONS.sunrise} label="Sunrise" className="size-5 text-muted" />
                  {formatClock(sun.sunrise, timeZone, prefs)}
                </span>
                <span className="inline-flex items-center gap-1">
                  <WeatherIcon name={METRIC_ICONS.sunset} label="Sunset" className="size-5 text-muted" />
                  {formatClock(sun.sunset, timeZone, prefs)}
                </span>
              </span>
            )}
          </li>
        )}
      </ul>

      {!compact && <SourceList sources={sources} timeZone={timeZone} prefs={prefs} values={v} />}
      <Attribution sources={[...sources, ...(isValue(aqi) && air ? [air.source] : [])]} />
    </div>
  )
}

function MetricCell({ metric, value, sources, timeZone, prefs, extra }: { metric: string; value: MetricValue; sources: Source[]; timeZone: string; prefs?: Prefs; extra?: MetricValue }) {
  const src = sources.find((s) => s.provider === value.provider)
  const provenance = `${src ? sourceName(src) : value.provider} · ${classificationLabel(value.classification)} · ${formatClock(value.time, timeZone, prefs)} · ${freshnessLabel(value.freshness)}`
  const stale = value.freshness === 'stale' || value.freshness === 'expired'
  return (
    <Tooltip content={provenance}>
      <li className="flex flex-col gap-0.5 bg-surface px-3 py-2">
        <span className="flex items-center gap-1.5 text-micro text-muted">
          {metricLabel(metric)}
          {!isMeasured(value.classification) && <span className="font-normal text-faint">modeled</span>}
          {stale && <span className="text-warning-fg">{freshnessLabel(value.freshness).toLowerCase()}</span>}
        </span>
        <span className="flex items-center gap-1.5 text-[14px] font-medium text-primary tabular">
          {formatValue(value.value, value.unit)}
          {extra && isValue(extra.value) && (
            <span className="inline-flex items-center gap-0.5 text-meta font-normal text-muted">
              <WindArrow from={extra.value} className="size-4" />
              {compass(extra.value)}
            </span>
          )}
        </span>
        <span className="sr-only">{provenance}</span>
      </li>
    </Tooltip>
  )
}

/** SourceList says which provider supplied which values, and how fresh each is. */
export function SourceList({ sources, timeZone, prefs, values }: { sources: Source[]; timeZone: string; prefs?: Prefs; values?: Record<string, MetricValue> }) {
  if (sources.length === 0) return null
  const fallback = sources.length > 1 && !sources[0]!.used && sources.some((s) => s.used)
  return (
    <div className="flex flex-col gap-1">
      <h3 className="text-micro text-muted">Sources</h3>
      <ul className="flex flex-col gap-1 text-meta font-normal">
        {sources.map((s) => {
          const metrics = values ? Object.entries(values).filter(([, x]) => x.provider === s.provider) : []
          return (
            <li key={`${s.provider}-${s.station ?? ''}`} className="flex flex-wrap items-center gap-x-2 gap-y-0.5 text-secondary">
              <span className={cn('font-medium', s.used ? 'text-primary' : 'text-muted')}>{sourceName(s)}</span>
              <ClassificationChip classification={s.classification} />
              <span className="text-muted tabular">{formatClock(s.time, timeZone, prefs)}</span>
              <FreshnessBadge freshness={s.freshness} />
              {!s.used && <span className="text-muted">not used</span>}
              {metrics.length > 0 && <span className="text-muted">{metrics.map(([m]) => metricLabel(m).toLowerCase()).join(', ')}</span>}
              {s.note && <span className="text-muted">({s.note})</span>}
            </li>
          )
        })}
      </ul>
      {fallback && <p className="text-meta font-normal text-warning-fg">The preferred source had nothing usable; a fallback answered.</p>}
    </div>
  )
}

/** aqiLabel names a European AQI band. */
export function aqiLabel(v: number): string {
  if (v <= 20) return 'good'
  if (v <= 40) return 'fair'
  if (v <= 60) return 'moderate'
  if (v <= 80) return 'poor'
  if (v <= 100) return 'very poor'
  return 'extremely poor'
}
