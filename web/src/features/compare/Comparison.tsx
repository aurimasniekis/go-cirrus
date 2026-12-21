import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { GitCompareArrows } from 'lucide-react'
import { SWATCH } from '@/components/charts/colors'
import { ChartLegend, TimeChart, type ChartSeries, type LegendItem } from '@/components/charts/TimeChart'
import { Badge } from '@/components/ui/badge'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { NativeSelect } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Segmented } from '@/components/ui/segmented'
import { compareQuery } from '@/lib/api/queries'
import type { Comparison, Location, Preferences } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { timeAxis } from '@/features/weather/chart'
import { formatClock, formatDateTimeIn, formatDayMonth, formatValue, formatWeekday, isValue, localDate, MISSING } from '@/features/weather/format'
import { usePrefs } from '@/features/weather/hooks'
import { Attribution, useProviders } from '@/features/weather/providers'
import { FreshnessBadge } from '@/features/weather/status'
import { axisOf, COMPARE_HOURS, COMPARE_METRICS, comparisonTimes, DAILY_OF, disagreementThreshold, seriesOn, type CompareMetric } from './data'

/**
 * ComparisonPanel lays the latest forecast of every provider side by side for
 * one metric: a line each in the provider's colour over the spread between
 * them, then the hours of a chosen day and the days in a table. Forecasts are
 * compared, never averaged.
 */
export function ComparisonPanel({ location }: { location: Location }) {
  const prefs = usePrefs()
  const [metric, setMetric] = React.useState<CompareMetric>('temperature')
  const [hours, setHours] = React.useState<number>(72)
  const [hidden, setHidden] = React.useState<Set<string>>(new Set())
  const [showSpread, setShowSpread] = React.useState(true)
  const q = useQuery(compareQuery(location.id, metric, hours))
  const providers = useProviders()
  const metricId = React.useId()

  return (
    <section aria-labelledby={`${metricId}-h`} className="flex flex-col gap-3">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div>
          <h3 id={`${metricId}-h`} className="text-section text-primary">
            Compare providers
          </h3>
          <p className="text-meta font-normal text-muted">The latest forecast of every provider, hour by hour. The shaded band is their spread (lowest to highest), not an average.</p>
        </div>
        <div className="flex flex-wrap items-end gap-2">
          <div className="flex flex-col gap-1">
            <Label htmlFor={metricId}>Measurement</Label>
            <NativeSelect id={metricId} value={metric} onChange={(e) => setMetric(e.target.value as CompareMetric)} className="w-44">
              {COMPARE_METRICS.map((m) => (
                <option key={m.value} value={m.value}>
                  {m.label}
                </option>
              ))}
            </NativeSelect>
          </div>
          <Segmented size="md" label="Time range" value={String(hours)} onValueChange={(v) => setHours(Number(v))} options={COMPARE_HOURS.map((h) => ({ value: String(h), label: h < 120 ? `${h} h` : `${h / 24} d` }))} />
        </div>
      </div>
      {q.isPending && <Skeleton className="h-64" />}
      {q.isError && !q.data && <ErrorState title="The comparison could not be loaded" error={q.error} onRetry={() => void q.refetch()} className="py-8" />}
      {q.data && (
        <ComparisonBody
          data={q.data}
          metric={metric}
          location={location}
          prefs={prefs}
          busy={q.isFetching && q.isPlaceholderData}
          color={providers.color}
          hidden={hidden}
          onToggle={(slug) => setHidden((h) => (h.has(slug) ? new Set([...h].filter((x) => x !== slug)) : new Set([...h, slug])))}
          showSpread={showSpread}
          onToggleSpread={() => setShowSpread((s) => !s)}
        />
      )}
    </section>
  )
}

function ComparisonBody({
  data,
  metric,
  location,
  prefs,
  busy,
  color,
  hidden,
  onToggle,
  showSpread,
  onToggleSpread,
}: {
  data: Comparison
  metric: CompareMetric
  location: Location
  prefs: Preferences | undefined
  busy: boolean
  color: (slug: string) => ChartSeries['color']
  hidden: Set<string>
  onToggle: (slug: string) => void
  showSpread: boolean
  onToggleSpread: () => void
}) {
  const tz = location.timezone
  const unit = data.unit
  const times = React.useMemo(() => comparisonTimes(data), [data])
  const list = React.useMemo(() => data.series ?? [], [data.series])
  const label = COMPARE_METRICS.find((m) => m.value === metric)?.label ?? metric
  const threshold = disagreementThreshold(metric, unit)
  const spreadBy = React.useMemo(() => new Map((data.spread ?? []).map((s) => [Date.parse(s.time), s])), [data.spread])
  const fmt = (v: number | null | undefined) => formatValue(v, unit)

  const series: ChartSeries[] = React.useMemo(() => {
    const band: ChartSeries[] = [
      { label: 'Highest', values: times.map((t) => spreadBy.get(t)?.max ?? null), color: 'chart-band', kind: 'band', hidden: !showSpread },
      { label: 'Lowest', values: times.map((t) => spreadBy.get(t)?.min ?? null), color: 'chart-band', kind: 'band', hidden: !showSpread },
    ]
    return [
      ...band,
      ...list.map(
        (s): ChartSeries => ({
          label: s.source.provider_name || s.source.provider,
          values: seriesOn(times, s.points),
          color: color(s.source.provider),
          kind: metric === 'precipitation' ? 'step' : 'line',
          hidden: hidden.has(s.source.provider),
        }),
      ),
    ]
  }, [times, spreadBy, list, color, hidden, metric, showSpread])

  const legend: LegendItem[] = list.map((s) => {
    const n = (s.points ?? []).filter((p) => isValue(p.value)).length
    return {
      label: s.source.provider_name || s.source.provider,
      color: color(s.source.provider),
      hidden: hidden.has(s.source.provider),
      note: n === 0 ? 'no data' : n < times.length * 0.9 ? `${times.length - n} h missing` : undefined,
    }
  })

  const days = React.useMemo(() => [...new Set(times.map((t) => localDate(t, tz)))], [times, tz])
  const [day, setDay] = React.useState<string>()
  const chosenDay = day && days.includes(day) ? day : days[0]
  const [cursor, setCursor] = React.useState<number | null>(null)
  const axis = timeAxis(tz, prefs)

  if (list.length === 0)
    return <EmptyState icon={GitCompareArrows} title="No forecasts to compare yet" description="Providers with an hourly forecast for this location appear here once their first forecast is collected." className="py-10" />

  const dayTimes = times.filter((t) => localDate(t, tz) === chosenDay)
  const disagreements = times.filter((t) => {
    const s = spreadBy.get(t)
    return s && s.providers > 1 && s.max - s.min >= threshold
  }).length

  return (
    <div className={cn('flex flex-col gap-4 transition-opacity', busy && 'opacity-60')}>
      <div className="rounded-lg border border-subtle bg-surface p-3 md:p-4">
        <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
          <ChartLegend items={legend} onToggle={(i) => onToggle(list[i]!.source.provider)} />
          <ChartLegend items={[{ label: 'Spread', color: 'chart-band', hidden: !showSpread }]} onToggle={onToggleSpread} />
        </div>
        <TimeChart
          label={`${label} forecast of ${list.length} providers, next ${Math.round(times.length)} hours`}
          times={times}
          series={series}
          bands={[{ upper: 0, lower: 1 }]}
          unit={unit}
          height={240}
          formatValue={fmt}
          showNow
          onCursor={setCursor}
          {...axisOf(metric)}
          {...axis}
        />
        <div className="mt-2 flex flex-wrap items-center justify-between gap-2 text-meta font-normal text-muted">
          <span>
            {disagreements > 0 ? (
              <>
                Providers differ by {formatValue(threshold, unit)} or more in {disagreements} {disagreements === 1 ? 'hour' : 'hours'}.
              </>
            ) : (
              'No material disagreement between providers in this range.'
            )}
          </span>
          {cursor !== null && times[cursor] !== undefined && spreadBy.get(times[cursor]!) && (
            <span className="font-mono tabular">
              {formatDateTimeIn(times[cursor]!, tz, prefs)}: spread {fmt(spreadBy.get(times[cursor]!)!.min)} – {fmt(spreadBy.get(times[cursor]!)!.max)}
            </span>
          )}
        </div>
        <SourceList data={data} tz={tz} prefs={prefs} color={color} />
        <Attribution sources={list.map((s) => s.source)} className="mt-2" />
      </div>

      <section aria-labelledby="cmp-hours" className="flex flex-col gap-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <h4 id="cmp-hours" className="text-meta text-secondary">
            Hour by hour
          </h4>
          <Segmented
            size="sm"
            label="Day"
            value={chosenDay ?? ''}
            onValueChange={setDay}
            options={days.slice(0, 7).map((d) => ({ value: d, label: formatWeekday(d, tz) === 'Today' || formatWeekday(d, tz) === 'Tomorrow' ? formatWeekday(d, tz) : `${formatWeekday(d, tz)} ${formatDayMonth(d).split(' ')[0]}` }))}
          />
        </div>
        <div className="max-h-96 overflow-auto rounded-lg border border-subtle bg-surface">
          <table className="w-full border-separate border-spacing-0 text-[13px]" aria-label={`${label} by provider, ${chosenDay ? formatDayMonth(chosenDay) : ''}`}>
            <thead className="sticky top-0 z-10 bg-surface">
              <tr className="text-micro text-muted">
                <th scope="col" className="h-8 border-b border-subtle px-3 text-left">
                  Time
                </th>
                {list.map((s) => (
                  <th key={s.source.provider} scope="col" className="h-8 border-b border-subtle px-3 text-right whitespace-nowrap">
                    {s.source.provider_name || s.source.provider}
                  </th>
                ))}
                <th scope="col" className="h-8 border-b border-subtle px-3 text-right">
                  Spread
                </th>
              </tr>
            </thead>
            <tbody>
              {dayTimes.map((t) => {
                const sp = spreadBy.get(t)
                const wide = !!sp && sp.providers > 1 && sp.max - sp.min >= threshold
                const at = times.indexOf(t)
                return (
                  <tr key={t} data-selected={at === cursor || undefined} className="group data-selected:bg-accent-soft">
                    <th scope="row" className="border-b border-subtle px-3 py-1 text-left font-mono font-normal text-secondary tabular group-last:border-b-0">
                      {formatClock(t, tz, prefs)}
                    </th>
                    {list.map((s, i) => {
                      const v = series[i + 2]!.values[at]
                      return (
                        <td key={s.source.provider} className={cn('border-b border-subtle px-3 py-1 text-right font-mono tabular group-last:border-b-0', isValue(v) ? 'text-primary' : 'text-muted')}>
                          {fmt(v)}
                        </td>
                      )
                    })}
                    <td className="border-b border-subtle px-3 py-1 text-right whitespace-nowrap group-last:border-b-0">
                      {sp && sp.providers > 1 ? (
                        <span className={cn('font-mono tabular', wide ? 'text-warning-fg' : 'text-muted')}>
                          {formatValue(sp.max - sp.min, unit, { bare: true })}
                          {wide && (
                            <Badge tone="warning" className="ml-1.5">
                              Disagree
                            </Badge>
                          )}
                        </span>
                      ) : (
                        <span className="text-muted">{MISSING}</span>
                      )}
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      </section>

      <DailyComparison data={data} metric={metric} tz={tz} color={color} />
    </div>
  )
}

function SourceList({ data, tz, prefs, color }: { data: Comparison; tz: string; prefs: Preferences | undefined; color: (slug: string) => ChartSeries['color'] }) {
  return (
    <ul className="mt-3 flex flex-wrap gap-x-4 gap-y-1 border-t border-subtle pt-2 text-meta font-normal text-muted" aria-label="Forecasts compared">
      {(data.series ?? []).map((s) => (
        <li key={s.source.provider} className="flex items-center gap-1.5">
          <span aria-hidden="true" className={cn('size-2 rounded-full', SWATCH[color(s.source.provider)] ?? 'bg-muted')} />
          <span className="text-secondary">{s.source.provider_name}</span>
          <span>{s.source.time ? `issued ${formatDateTimeIn(s.source.time, tz, prefs)}` : 'no issue time'}</span>
          <FreshnessBadge freshness={s.source.freshness} quiet />
        </li>
      ))}
    </ul>
  )
}

/** DailyComparison puts the providers' days side by side: low and high, totals or maxima. */
function DailyComparison({ data, metric, tz, color }: { data: Comparison; metric: CompareMetric; tz: string; color: (slug: string) => ChartSeries['color'] }) {
  const providers = Object.keys(data.daily ?? {})
  const names = new Map((data.series ?? []).map((s) => [s.source.provider, s.source.provider_name || s.source.provider]))
  const dates = [...new Set(providers.flatMap((p) => Object.keys(data.daily[p] ?? {})))].sort()
  const keys = DAILY_OF[metric]
  const threshold = disagreementThreshold(metric, data.unit)
  if (providers.length === 0 || dates.length === 0) return null
  return (
    <section aria-labelledby="cmp-days" className="flex flex-col gap-2">
      <h4 id="cmp-days" className="text-meta text-secondary">
        Day by day <span className="font-normal text-muted">· {keys.map((k) => k.label.toLowerCase()).join(' and ')}</span>
      </h4>
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- a scrolling region has to be reachable by keyboard */}
      <div role="region" aria-label="Daily forecast by provider" tabIndex={0} className="relative overflow-x-auto rounded-lg border border-subtle bg-surface outline-none focus-visible:ring-[3px] focus-visible:ring-accent/25">
        <table className="w-full border-separate border-spacing-0 text-[13px]" aria-label="Daily forecast by provider">
          <thead>
            <tr className="text-micro text-muted">
              <th scope="col" className="h-8 border-b border-subtle px-3 text-left">
                Day
              </th>
              {providers.map((p) => (
                <th key={p} scope="col" className="h-8 border-b border-subtle px-3 text-right whitespace-nowrap">
                  <span className="inline-flex items-center gap-1.5">
                    <span aria-hidden="true" className={cn('size-2 rounded-full', SWATCH[color(p)] ?? 'bg-muted')} />
                    {names.get(p) ?? p}
                  </span>
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {dates.map((d) => {
              const firstKey = keys[keys.length - 1]!.key
              const vals = providers.map((p) => data.daily[p]?.[d]?.values[firstKey]).filter(isValue)
              const wide = vals.length > 1 && Math.max(...vals) - Math.min(...vals) >= threshold
              return (
                <tr key={d} className="group">
                  <th scope="row" className="border-b border-subtle px-3 py-1.5 text-left font-medium whitespace-nowrap text-primary group-last:border-b-0">
                    {formatWeekday(d, tz)} <span className="font-normal text-muted">{formatDayMonth(d)}</span>
                    {wide && (
                      <Badge tone="warning" className="ml-1.5">
                        Disagree
                      </Badge>
                    )}
                  </th>
                  {providers.map((p) => {
                    const day = data.daily[p]?.[d]
                    return (
                      <td key={p} className="border-b border-subtle px-3 py-1.5 text-right font-mono whitespace-nowrap text-secondary tabular group-last:border-b-0">
                        {keys.map((k, i) => (
                          <span key={k.key} className={cn(i > 0 && 'ml-2', i === keys.length - 1 ? 'text-primary' : 'text-muted')}>
                            {formatValue(day?.values[k.key], data.unit)}
                          </span>
                        ))}
                        {day?.derived && day.coverage < 0.999 && <span className="block text-micro text-muted">{Math.round(day.coverage * 100)}% of day</span>}
                      </td>
                    )
                  })}
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
    </section>
  )
}
