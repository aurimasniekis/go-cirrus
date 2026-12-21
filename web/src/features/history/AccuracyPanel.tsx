import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { Target } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { NativeSelect } from '@/components/ui/input'
import { Notice } from '@/components/ui/notice'
import { formatLocalDate, formatNumber, formatValue, isValue, metricLabel, MISSING } from '@/features/weather/format'
import { Attribution, useProviders } from '@/features/weather/providers'
import { accuracyQuery, metricsQuery, providerTypesQuery } from '@/lib/api/queries'
import type { Accuracy, Score } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import type { ExplorerContext } from './HistoryExplorer'
import { Panel } from './parts'

/** Fewer pairs than this say little about a provider. */
export const MIN_SAMPLES = 24

/** Metrics worth scoring first; the rest of the hourly ones follow. */
const COMMON = ['temperature', 'precipitation_probability', 'precipitation', 'wind_speed', 'wind_gust', 'humidity', 'pressure_msl', 'cloud_cover', 'dew_point']

/**
 * AccuracyPanel scores the forecasts Cirrus kept against what a station
 * measured later, by provider and by how far ahead the forecast was made.
 */
export function AccuracyPanel({ ctx }: { ctx: ExplorerContext }) {
  const { location, filters, set, period, prefs } = ctx
  const metric = filters.score ?? 'temperature'
  const metrics = useQuery(metricsQuery)
  const point = (metrics.data ?? []).filter((m) => m.scope === 'point' && m.key !== 'is_day')
  const ordered = [...COMMON.filter((k) => point.some((m) => m.key === k)), ...point.map((m) => m.key).filter((k) => !COMMON.includes(k))]
  const acc = useQuery(accuracyQuery(location.id, { metric, from: period.from, to: period.to }))
  const id = React.useId()

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-end gap-3">
        <div className="flex flex-col gap-1">
          <label htmlFor={`${id}-metric`} className="text-meta text-secondary">
            Measurement
          </label>
          <NativeSelect id={`${id}-metric`} value={metric} onChange={(e) => set({ score: e.target.value === 'temperature' ? undefined : e.target.value })} className="w-full sm:w-60">
            {(ordered.length ? ordered : ['temperature']).map((k) => (
              <option key={k} value={k}>
                {point.find((m) => m.key === k)?.name ?? metricLabel(k)}
              </option>
            ))}
          </NativeSelect>
        </div>
        <p className="pb-1.5 text-meta font-normal text-muted">
          {formatLocalDate(period.from, prefs)} – {formatLocalDate(period.to, prefs)} (the period chosen above)
        </p>
      </div>
      {acc.isPending && <Skeleton className="h-64" />}
      {acc.isError && <ErrorState title="Accuracy could not be worked out" error={acc.error} onRetry={() => void acc.refetch()} />}
      {acc.data && <Scores acc={acc.data} />}
    </div>
  )
}

function Scores({ acc }: { acc: Accuracy }) {
  const providers = useProviders()
  const brier = acc.metric === 'precipitation_probability'
  const results = acc.results ?? []
  const buckets = results[0]?.scores?.map((s) => s.lead) ?? []
  const total = results.reduce((n, r) => n + (r.scores ?? []).reduce((m, s) => m + s.n, 0), 0)
  const types = useQuery(providerTypesQuery)
  // Attribution belongs to the kind of provider.
  const credit = (slug: string) => {
    const type = providers.data?.find((p) => p.slug === slug)?.type
    return types.data?.find((t) => t.type === type)?.attribution ?? ''
  }
  const slugs = [...new Set([acc.truth, ...results.map((r) => r.provider)].filter(Boolean))]
  const sources = slugs.map((slug) => ({ provider: slug, provider_name: providers.name(slug), attribution: credit(slug), freshness: 'fresh' as const, used: true }))

  const explanation = brier ? (
    <>
      Each hourly chance of precipitation is compared with whether {providers.name(acc.truth) || 'the station'} then measured at least 0.1 mm in that hour. The <abbr title="Mean squared difference between the forecast probability and what happened (1 or 0)">Brier score</abbr> is 0 for perfect forecasts; always forecasting 50% scores 0.25. Lower is better.
    </>
  ) : (
    <>
      Each forecast Cirrus kept is compared with what {acc.truth ? providers.name(acc.truth) : 'a station'} measured at that hour; only measurements count as truth, never models. <strong className="font-medium text-secondary">MAE</strong> is the typical miss, <strong className="font-medium text-secondary">bias</strong> the average signed error (positive: forecasts too high), <strong className="font-medium text-secondary">RMSE</strong> weighs large misses more. Lead is how far ahead the forecast was made.
    </>
  )

  if (acc.note || !acc.truth) {
    return (
      <Panel title={`Accuracy of ${metricLabel(acc.metric).toLowerCase()} forecasts`} description={explanation}>
        <EmptyState icon={Target} title="No measured truth" description={acc.note ? capitalise(acc.note) + '.' : 'There are no measured observations in this period to score forecasts against.'} className="py-8" />
      </Panel>
    )
  }

  return (
    <Panel
      title={`Accuracy of ${metricLabel(acc.metric).toLowerCase()} forecasts`}
      description={explanation}
      footer={<Attribution sources={sources} />}
      actions={
        <Badge tone="success" title="Provider whose measurements are the reference">
          Truth: {providers.name(acc.truth)}, measured
        </Badge>
      }
    >
      {total === 0 ? (
        <EmptyState
          icon={Target}
          title="No forecasts to score yet"
          description="Forecasts are scored once the hour they were made for has been measured. Scores fill in as Cirrus keeps forecasts over the coming days."
          className="py-8"
        />
      ) : (
        <>
          {results.some((r) => (r.scores ?? []).some((s) => s.n > 0 && s.n < MIN_SAMPLES)) && (
            <Notice tone="neutral" className="mb-3">
              Scores from fewer than {MIN_SAMPLES} forecast–measurement pairs are marked “few”: they can change a lot as more arrive.
            </Notice>
          )}
          {/* eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- a scrolling region has to be reachable by keyboard */}
          <div role="region" aria-label="Forecast accuracy" tabIndex={0} className="-mx-4 relative overflow-x-auto outline-none focus-visible:ring-[3px] focus-visible:ring-accent/25">
            <table className="w-full min-w-[40rem] border-collapse text-[13px]">
              <caption className="sr-only">
                Forecast accuracy by provider and lead time{acc.unit ? `, in ${acc.unit}` : ''}
              </caption>
              <thead>
                <tr className="border-b border-subtle text-meta text-secondary">
                  <th scope="col" className="px-4 py-2 text-left font-medium">
                    Provider
                  </th>
                  {buckets.map((b) => (
                    <th key={b.label} scope="col" className="px-3 py-2 text-right font-medium">
                      {leadLabel(b.label)}
                      <span className="block text-micro font-normal text-muted">lead</span>
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {results.map((r) => (
                  <tr key={r.provider} className="border-b border-subtle align-top last:border-b-0">
                    <th scope="row" className="px-4 py-2 text-left font-normal text-primary">
                      {providers.name(r.provider)}
                    </th>
                    {(r.scores ?? []).map((s) => (
                      <td key={s.lead.label} className="px-3 py-2 text-right">
                        <ScoreCell s={s} unit={acc.unit} brier={brier} />
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </Panel>
  )
}

function ScoreCell({ s, unit, brier }: { s: Score; unit: string; brier: boolean }) {
  if (s.n === 0) return <span className="text-muted">{MISSING}</span>
  const few = s.n < MIN_SAMPLES
  const head = brier ? formatNumber(s.brier, '', { decimals: 3 }) : formatValue(s.mae, unit)
  return (
    <div className={cn('flex flex-col items-end gap-0.5', few && 'opacity-70')}>
      <span className="font-mono text-primary tabular" title={brier ? 'Brier score' : 'Mean absolute error'}>
        {head}
      </span>
      {!brier && (
        <span className="font-mono text-micro text-muted tabular">
          <span title="Bias: mean of forecast minus measured">bias {isValue(s.bias) ? formatValue(s.bias, unit, { signed: true }) : MISSING}</span>
          <span aria-hidden="true"> · </span>
          <span title="Root mean square error">RMSE {formatValue(s.rmse, unit)}</span>
        </span>
      )}
      <span className="text-micro text-muted tabular">
        n = {s.n}
        {few && (
          <Badge tone="warning" className="ml-1 h-4 px-1 text-[10px]">
            few
          </Badge>
        )}
      </span>
    </div>
  )
}

const leadLabel = (l: string) => l.replace('-', '–').replace(/h$/, ' h')
const capitalise = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)
