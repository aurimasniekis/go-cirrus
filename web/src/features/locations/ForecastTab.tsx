import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { CloudOff } from 'lucide-react'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { NativeSelect } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Notice } from '@/components/ui/notice'
import { Segmented } from '@/components/ui/segmented'
import { forecastQuery, providerTypesQuery } from '@/lib/api/queries'
import type { Forecast, Location, Preferences } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { formatDateTimeIn, metricLabel } from '@/features/weather/format'
import { usePrefs } from '@/features/weather/hooks'
import { Attribution, useProviders } from '@/features/weather/providers'
import { FreshnessBadge } from '@/features/weather/status'
import { ComparisonPanel } from '@/features/compare/Comparison'
import { EvolutionPanel } from '@/features/compare/Evolution'
import { DailyTable, HourlyCharts } from '@/features/compare/ForecastCharts'

type View = 'forecast' | 'compare' | 'evolution'
const HOURS = [48, 72, 120, 168] as const

/**
 * ForecastTab is the forecast of a location: one provider's hourly and daily
 * forecast (the preferred one unless another is picked), the providers
 * compared, and how a forecast changed between issues.
 */
export function ForecastTab({ location }: { location: Location }) {
  const [view, setView] = React.useState<View>('forecast')
  return (
    <div className="flex flex-col gap-4">
      <Segmented
        label="Forecast view"
        value={view}
        onValueChange={setView}
        options={[
          { value: 'forecast', label: 'Forecast' },
          { value: 'compare', label: 'Compare providers' },
          { value: 'evolution', label: 'Evolution' },
        ]}
        className="self-start max-sm:self-stretch"
      />
      {view === 'forecast' && <SingleForecast location={location} />}
      {view === 'compare' && <ComparisonPanel location={location} />}
      {view === 'evolution' && <EvolutionPanel location={location} />}
    </div>
  )
}

function SingleForecast({ location }: { location: Location }) {
  const prefs = usePrefs()
  const providers = useProviders()
  const types = useQuery(providerTypesQuery)
  const [provider, setProvider] = React.useState('')
  const [hours, setHours] = React.useState<number>(48)
  const q = useQuery(forecastQuery(location.id, { provider: provider || undefined, hours, days: 10 }))
  const id = React.useId()
  const forecasting = (providers.data ?? []).filter((p) => p.enabled && (types.data ?? []).find((t) => t.type === p.type)?.capabilities?.some((c) => c.capability === 'hourly_forecast'))
  const fc = q.data
  const points = React.useMemo(() => {
    const from = Date.now() - 3600_000
    return (fc?.hourly ?? []).filter((p) => Date.parse(p.time) > from).slice(0, hours)
  }, [fc, hours])
  const tz = location.timezone

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <div className="flex flex-col gap-1">
          <Label htmlFor={`${id}-p`}>Provider</Label>
          <NativeSelect id={`${id}-p`} value={provider} onChange={(e) => setProvider(e.target.value)} className="w-56">
            <option value="">Preferred (automatic)</option>
            {forecasting.map((p) => (
              <option key={p.slug} value={p.slug}>
                {p.name}
              </option>
            ))}
          </NativeSelect>
        </div>
        <Segmented size="md" label="Hours shown" value={String(hours)} onValueChange={(v) => setHours(Number(v))} options={HOURS.map((h) => ({ value: String(h), label: h <= 72 ? `${h} h` : `${h / 24} d` }))} />
      </div>

      {q.isPending && (
        <div className="flex flex-col gap-3">
          <Skeleton className="h-16" />
          <Skeleton className="h-48" />
          <Skeleton className="h-28" />
        </div>
      )}
      {q.isError && !fc && <ErrorState title="The forecast could not be loaded" error={q.error} onRetry={() => void q.refetch()} className="py-10" />}
      {fc && (fc.hourly?.length ?? 0) === 0 && (fc.daily?.length ?? 0) === 0 && (
        <>
          <SourceSummary forecast={fc} tz={tz} prefs={prefs} />
          <EmptyState
            icon={CloudOff}
            title={provider ? 'This provider has no forecast for the location yet' : 'No forecast yet'}
            description={fc.source.note ?? 'Forecasts appear after the first successful collection. The Sources tab shows when the next one runs.'}
            className="py-10"
          />
        </>
      )}
      {fc && ((fc.hourly?.length ?? 0) > 0 || (fc.daily?.length ?? 0) > 0) && (
        <div className={cn('flex flex-col gap-5 transition-opacity', q.isFetching && q.isPlaceholderData && 'opacity-60')}>
          <SourceSummary forecast={fc} tz={tz} prefs={prefs} />
          {points.length > 0 ? (
            <div className="rounded-lg border border-subtle bg-surface p-3 md:p-4">
              <h3 className="mb-3 text-section text-primary">Next {hours} hours</h3>
              <HourlyCharts forecast={fc} points={points} timeZone={tz} prefs={prefs} syncKey={`fc-${location.id}`} />
            </div>
          ) : (
            <Notice>This forecast has no hours from now on.</Notice>
          )}
          {(fc.daily?.length ?? 0) > 0 && (
            <section aria-label="Daily forecast" className="flex flex-col gap-2">
              <h3 className="text-section text-primary">Next {fc.daily!.length} days</h3>
              <DailyTable forecast={fc} days={fc.daily!} timeZone={tz} prefs={prefs} />
            </section>
          )}
          <Attribution sources={[fc.source, ...(fc.considered ?? []).filter((s) => s.used && s.provider !== fc.source.provider)]} />
        </div>
      )}
    </div>
  )
}

/**
 * SourceSummary says whose forecast this is, when it was made and fetched,
 * why it is not the preferred one when a fallback answered, and which
 * metrics another provider filled in.
 */
function SourceSummary({ forecast: fc, tz, prefs }: { forecast: Forecast; tz: string; prefs: Preferences | undefined }) {
  const hourlyBy = new Map<string, string[]>()
  for (const s of fc.supplements ?? []) {
    const name = s.source.provider_name || s.source.provider
    const label = metricLabel(s.metric) + (s.daily ? ' (daily)' : '')
    hourlyBy.set(name, [...(hourlyBy.get(name) ?? []), label])
  }
  const skipped = (fc.considered ?? []).filter((s) => !s.used && s.provider !== fc.source.provider)
  const hasData = !!fc.source.provider
  return (
    <div className="flex flex-col gap-2">
      {hasData && (
        <div className="flex flex-wrap items-center gap-x-4 gap-y-1 rounded-lg border border-subtle bg-surface px-3 py-2 text-meta font-normal text-muted">
          <span className="flex items-center gap-2">
            <span className="font-medium text-primary">{fc.source.provider_name || fc.source.provider}</span>
            <FreshnessBadge freshness={fc.source.freshness} />
          </span>
          {fc.model && (
            <span>
              Model <span className="font-mono text-secondary">{fc.model}</span>
            </span>
          )}
          <span>
            Issued <span className="text-secondary">{fc.issued_at ? formatDateTimeIn(fc.issued_at, tz, prefs) : 'not published'}</span>
          </span>
          <span>
            Fetched <span className="text-secondary">{formatDateTimeIn(fc.retrieved_at, tz, prefs)}</span>
          </span>
        </div>
      )}
      {fc.fallback && (
        <Notice tone="warning">
          <p className="font-medium">The preferred forecast is not available, so a fallback answers.</p>
          {skipped.length > 0 && (
            <ul className="mt-1 list-disc pl-5">
              {skipped.map((s) => (
                <li key={s.provider}>
                  {s.provider_name || s.provider}: {s.note ?? (s.freshness === 'expired' ? 'forecast too old' : s.freshness === 'unavailable' ? 'nothing collected' : s.freshness)}
                </li>
              ))}
            </ul>
          )}
        </Notice>
      )}
      {hourlyBy.size > 0 && (
        <p className="text-meta font-normal text-muted">
          {[...hourlyBy.entries()].map(([name, metrics], i) => (
            <React.Fragment key={name}>
              {i > 0 && ' '}
              <span className="text-secondary">{metrics.join(', ')}</span> from {name}, which {fc.source.provider_name || 'this forecast'} does not provide.
            </React.Fragment>
          ))}
        </p>
      )}
    </div>
  )
}
