import * as React from 'react'
import { useQueries, useQuery } from '@tanstack/react-query'
import { History } from 'lucide-react'
import { TimeChart } from '@/components/charts/TimeChart'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { Input, NativeSelect } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { forecastAtQuery, providerTypesQuery, snapshotsQuery } from '@/lib/api/queries'
import type { Location } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { timeAxis } from '@/features/weather/chart'
import { addDays, formatClock, formatDateTimeIn, formatNumber, formatValue, isValue, localDate, MISSING } from '@/features/weather/format'
import { usePrefs } from '@/features/weather/hooks'
import { Attribution, useProviders } from '@/features/weather/providers'
import { COMPARE_METRICS, type CompareMetric } from './data'
import { zonedTime } from './time'

/** How many stored forecasts are compared at most. */
const MAX_SNAPSHOTS = 10

/**
 * EvolutionPanel answers "how has the forecast for Saturday afternoon
 * changed?": the value a provider predicted for one hour, in each of its
 * stored forecasts made before that hour, ordered by when they were fetched.
 */
export function EvolutionPanel({ location }: { location: Location }) {
  const tz = location.timezone
  const prefs = usePrefs()
  const providers = useProviders()
  const types = useQuery(providerTypesQuery)
  const forecasting = (providers.data ?? []).filter((p) => p.enabled && (types.data ?? []).find((t) => t.type === p.type)?.capabilities?.some((c) => c.capability === 'hourly_forecast'))
  const [provider, setProvider] = React.useState('')
  const chosen = provider || forecasting[0]?.slug || ''
  const [metric, setMetric] = React.useState<CompareMetric>('temperature')
  const [date, setDate] = React.useState(() => addDays(localDate(new Date(), tz), 1))
  const [hour, setHour] = React.useState(15)
  const target = zonedTime(date, hour, tz)
  const id = React.useId()

  const now = Date.now()
  const snaps = useQuery(snapshotsQuery(location.id, { provider: chosen, to: new Date(Math.min(now, target)).toISOString(), limit: 100 }))
  const relevant = (snaps.data ?? [])
    .filter((s) => Date.parse(s.first_valid) <= target && Date.parse(s.last_valid) >= target && Date.parse(s.retrieved_at) <= target)
    .sort((a, b) => Date.parse(b.retrieved_at) - Date.parse(a.retrieved_at))
    .slice(0, MAX_SNAPSHOTS)
    .reverse()

  const forecasts = useQueries({
    queries: relevant.map((s) => {
      const at = s.retrieved_at
      const hours = Math.min(384, Math.max(1, Math.ceil((target - Date.parse(at)) / 3600_000) + 2))
      return forecastAtQuery(location.id, { provider: chosen, at, hours })
    }),
  })

  const rows = relevant.map((s, i) => {
    const fc = forecasts[i]?.data
    const pt = fc?.hourly?.find((p) => Date.parse(p.time) === target) ?? fc?.hourly?.find((p) => Date.parse(p.time) > target && Date.parse(p.time) - p.interval_seconds * 1000 < target)
    const v = pt?.values[metric]
    return {
      snapshot: s,
      loading: forecasts[i]?.isPending ?? true,
      value: isValue(v) ? v : null,
      at: pt?.time,
      unit: fc?.units?.[metric] ?? '',
      source: fc?.source,
    }
  })
  const unit = rows.find((r) => r.unit)?.unit ?? ''
  const label = COMPARE_METRICS.find((m) => m.value === metric)?.label ?? metric
  const loading = snaps.isPending || rows.some((r) => r.loading)
  const axis = timeAxis(tz, prefs)

  return (
    <section aria-labelledby={`${id}-h`} className="flex flex-col gap-3">
      <div>
        <h3 id={`${id}-h`} className="text-section text-primary">
          Forecast evolution
        </h3>
        <p className="text-meta font-normal text-muted">How one provider&apos;s forecast for a chosen hour changed, from its stored forecasts made before that hour.</p>
      </div>
      <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
        <div className="flex flex-col gap-1">
          <Label htmlFor={`${id}-p`}>Provider</Label>
          <NativeSelect id={`${id}-p`} value={chosen} onChange={(e) => setProvider(e.target.value)}>
            {forecasting.map((p) => (
              <option key={p.slug} value={p.slug}>
                {p.name}
              </option>
            ))}
          </NativeSelect>
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor={`${id}-m`}>Measurement</Label>
          <NativeSelect id={`${id}-m`} value={metric} onChange={(e) => setMetric(e.target.value as CompareMetric)}>
            {COMPARE_METRICS.map((m) => (
              <option key={m.value} value={m.value}>
                {m.label}
              </option>
            ))}
          </NativeSelect>
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor={`${id}-d`}>Target date</Label>
          <Input id={`${id}-d`} type="date" value={date} onChange={(e) => e.target.value && setDate(e.target.value)} />
        </div>
        <div className="flex flex-col gap-1">
          <Label htmlFor={`${id}-h2`}>Target time</Label>
          <NativeSelect id={`${id}-h2`} value={String(hour)} onChange={(e) => setHour(Number(e.target.value))}>
            {Array.from({ length: 24 }, (_, h) => (
              <option key={h} value={h}>
                {formatClock(zonedTime(date, h, tz), tz, prefs)}
              </option>
            ))}
          </NativeSelect>
        </div>
      </div>

      {snaps.isError && <ErrorState title="Stored forecasts could not be loaded" error={snaps.error} onRetry={() => void snaps.refetch()} className="py-8" />}
      {!snaps.isError && loading && chosen && <Skeleton className="h-48" />}
      {!snaps.isError && !loading && rows.length === 0 && (
        <EmptyState
          icon={History}
          title="No stored forecast covers that hour yet"
          description="Cirrus keeps a snapshot each time a provider's forecast changes. Choose a later hour, or wait until more forecasts are collected."
          className="py-10"
        />
      )}
      {!loading && rows.length > 0 && (
        <div className="rounded-lg border border-subtle bg-surface p-3 md:p-4">
          <p className="mb-2 text-meta font-normal text-muted">
            {label} at {formatDateTimeIn(target, tz, prefs)}, as forecast in {rows.length} stored {rows.length === 1 ? 'forecast' : 'forecasts'}
          </p>
          {rows.length > 1 && (
            <TimeChart
              label={`${label} forecast for ${formatDateTimeIn(target, tz, prefs)} by time of forecast`}
              times={rows.map((r) => Date.parse(r.snapshot.retrieved_at))}
              series={[{ label: `Forecast ${label.toLowerCase()}`, values: rows.map((r) => r.value), color: providers.color(chosen) }]}
              unit={unit}
              height={160}
              yMinSpan={metric === 'precipitation_probability' ? 20 : 2}
              formatValue={(v) => formatValue(v, unit)}
              {...axis}
            />
          )}
          {/* eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- a scrolling region has to be reachable by keyboard */}
          <div role="region" aria-label="Forecasts of the chosen hour" tabIndex={0} className="mt-3 relative overflow-x-auto outline-none focus-visible:ring-[3px] focus-visible:ring-accent/25">
            <table className="w-full border-separate border-spacing-0 text-[13px]" aria-label="Forecasts of the chosen hour">
              <thead>
                <tr className="text-micro text-muted">
                  <th scope="col" className="h-8 border-b border-subtle pr-3 text-left">
                    Fetched
                  </th>
                  <th scope="col" className="h-8 border-b border-subtle px-3 text-left max-sm:hidden">
                    Issued
                  </th>
                  <th scope="col" className="h-8 border-b border-subtle px-3 text-right">
                    Ahead
                  </th>
                  <th scope="col" className="h-8 border-b border-subtle px-3 text-right">
                    Forecast
                  </th>
                  <th scope="col" className="h-8 border-b border-subtle pl-3 text-right">
                    Change
                  </th>
                </tr>
              </thead>
              <tbody>
                {[...rows].reverse().map((r, i, all) => {
                  const prev = all[i + 1]
                  const change = isValue(r.value) && prev && isValue(prev.value) ? r.value - prev.value : null
                  const ref = Date.parse(r.snapshot.issued_at ?? r.snapshot.retrieved_at)
                  return (
                    <tr key={r.snapshot.id} className="group">
                      <td className="border-b border-subtle py-1 pr-3 text-secondary group-last:border-b-0">{formatDateTimeIn(r.snapshot.retrieved_at, tz, prefs)}</td>
                      <td className="border-b border-subtle px-3 py-1 text-muted group-last:border-b-0 max-sm:hidden">{r.snapshot.issued_at ? formatDateTimeIn(r.snapshot.issued_at, tz, prefs) : 'not published'}</td>
                      <td className="border-b border-subtle px-3 py-1 text-right font-mono text-muted tabular group-last:border-b-0">{Math.round((target - ref) / 3600_000)} h</td>
                      <td className="border-b border-subtle px-3 py-1 text-right font-mono text-primary tabular group-last:border-b-0">
                        {formatValue(r.value, unit)}
                        {r.at && Date.parse(r.at) !== target && <span className="block text-micro text-muted">step ending {formatClock(r.at, tz, prefs)}</span>}
                      </td>
                      <td className={cn('border-b border-subtle py-1 pl-3 text-right font-mono tabular group-last:border-b-0', change ? 'text-secondary' : 'text-muted')}>
                        {change === null ? MISSING : formatNumber(change, unit, { signed: true })}
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
          <Attribution sources={rows.map((r) => r.source).filter((s) => !!s)} className="mt-2" />
        </div>
      )}
    </section>
  )
}
