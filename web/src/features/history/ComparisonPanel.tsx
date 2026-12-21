import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { ErrorState, Skeleton } from '@/components/ui/feedback'
import { Input, NativeSelect } from '@/components/ui/input'
import { Notice } from '@/components/ui/notice'
import { classificationLabel, formatDayMonth, formatLocalDate, formatValue, isValue, MISSING } from '@/features/weather/format'
import { Attribution, useProviders } from '@/features/weather/providers'
import { statisticsQuery } from '@/lib/api/queries'
import type { Statistics } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import type { ExplorerContext } from './HistoryExplorer'
import { Panel } from './parts'
import { COMPARISONS, comparisonPeriods, type ComparisonPreset, type Period } from './range'

const METRICS = ['temperature_mean', 'temperature_min', 'temperature_max', 'precipitation_sum', 'wind_speed_max', 'wind_gust_max', 'snowfall_sum']

interface Line {
  label: string
  /** The value of a period, and its unit. */
  get: (s: Statistics) => { v?: number; unit: string; when?: string }
  /** Days are counted, not measured. */
  count?: boolean
}

const stat = (s: Statistics, m: string) => s.stats?.find((x) => x.metric === m)

const LINES: Line[] = [
  { label: 'Mean temperature', get: (s) => ({ v: stat(s, 'temperature_mean')?.mean, unit: stat(s, 'temperature_mean')?.unit ?? '' }) },
  { label: 'Mean daily low', get: (s) => ({ v: stat(s, 'temperature_min')?.mean, unit: stat(s, 'temperature_min')?.unit ?? '' }) },
  { label: 'Mean daily high', get: (s) => ({ v: stat(s, 'temperature_max')?.mean, unit: stat(s, 'temperature_max')?.unit ?? '' }) },
  { label: 'Lowest', get: (s) => ({ v: stat(s, 'temperature_min')?.min, unit: stat(s, 'temperature_min')?.unit ?? '', when: stat(s, 'temperature_min')?.min_date }) },
  { label: 'Highest', get: (s) => ({ v: stat(s, 'temperature_max')?.max, unit: stat(s, 'temperature_max')?.unit ?? '', when: stat(s, 'temperature_max')?.max_date }) },
  { label: 'Precipitation', get: (s) => ({ v: stat(s, 'precipitation_sum')?.sum, unit: stat(s, 'precipitation_sum')?.unit ?? '' }) },
  { label: 'Snowfall', get: (s) => ({ v: stat(s, 'snowfall_sum')?.sum, unit: stat(s, 'snowfall_sum')?.unit ?? '' }) },
  { label: 'Strongest gust', get: (s) => ({ v: stat(s, 'wind_gust_max')?.max, unit: stat(s, 'wind_gust_max')?.unit ?? '', when: stat(s, 'wind_gust_max')?.max_date }) },
  { label: 'Wet days (≥ 1 mm)', count: true, get: (s) => ({ v: s.days_with_data ? (s.counts?.wet_days ?? 0) : undefined, unit: '' }) },
  { label: 'Frost days', count: true, get: (s) => ({ v: s.days_with_data ? (s.counts?.frost_days ?? 0) : undefined, unit: '' }) },
  { label: 'Ice days', count: true, get: (s) => ({ v: s.days_with_data ? (s.counts?.ice_days ?? 0) : undefined, unit: '' }) },
  { label: 'Warm days (≥ 25 °C)', count: true, get: (s) => ({ v: s.days_with_data ? (s.counts?.warm_days ?? 0) : undefined, unit: '' }) },
  { label: 'Hot days (≥ 30 °C)', count: true, get: (s) => ({ v: s.days_with_data ? (s.counts?.hot_days ?? 0) : undefined, unit: '' }) },
]

/**
 * ComparisonPanel sets two periods side by side: this week and the last,
 * this month and the previous, this year and the last, or any two. Totals
 * and day counts depend on how many days each period has data for, so a
 * period with gaps is pointed out.
 */
export function ComparisonPanel({ ctx }: { ctx: ExplorerContext }) {
  const { location, filters, set, today, prefs } = ctx
  const preset: ComparisonPreset = filters.compare ?? 'week'
  const pair = comparisonPeriods(preset, today, prefs?.week_start ?? 'monday', { a1: filters.a1, a2: filters.a2, b1: filters.b1, b2: filters.b2 })
  const q = (p: Period) => statisticsQuery(location.id, { from: p.from, to: p.to, units: filters.units, provider: filters.provider, metrics: METRICS })
  const a = useQuery(q(pair.a))
  const b = useQuery(q(pair.b))
  const id = React.useId()

  const customDates = (k: 'a' | 'b') => {
    const p = pair[k]
    const [f, t] = k === 'a' ? (['a1', 'a2'] as const) : (['b1', 'b2'] as const)
    return (
      <fieldset className="flex flex-wrap items-center gap-1.5">
        <legend className="sr-only">{p.label}</legend>
        <span className="w-16 text-meta text-secondary" aria-hidden="true">
          {p.label}
        </span>
        <Input aria-label={`${p.label} from`} type="date" value={p.from} max={today} onChange={(e) => e.target.value && set({ compare: 'custom', ...pinned(), [f]: e.target.value })} className="w-36 tabular" />
        <span aria-hidden="true" className="text-muted">
          –
        </span>
        <Input aria-label={`${p.label} to`} type="date" value={p.to} max={today} onChange={(e) => e.target.value && set({ compare: 'custom', ...pinned(), [t]: e.target.value })} className="w-36 tabular" />
      </fieldset>
    )
  }
  // Once one date is edited, all four are kept, so the others do not move with it.
  const pinned = () => ({ a1: pair.a.from, a2: pair.a.to, b1: pair.b.from, b2: pair.b.to })

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-end gap-3">
        <div className="flex flex-col gap-1">
          <label htmlFor={`${id}-preset`} className="text-meta text-secondary">
            Compare
          </label>
          <NativeSelect id={`${id}-preset`} value={preset} onChange={(e) => set({ compare: e.target.value as ComparisonPreset })} className="w-full sm:w-64">
            {COMPARISONS.map((c) => (
              <option key={c.value} value={c.value}>
                {c.label}
              </option>
            ))}
          </NativeSelect>
        </div>
        {preset === 'custom' && (
          <div className="flex flex-col gap-1.5">
            {customDates('a')}
            {customDates('b')}
          </div>
        )}
      </div>
      {(a.isPending || b.isPending) && <Skeleton className="h-96" />}
      {(a.isError || b.isError) && <ErrorState title="The periods could not be summarised" error={a.error ?? b.error} onRetry={() => void Promise.all([a.refetch(), b.refetch()])} />}
      {a.data && b.data && <Table a={a.data} b={b.data} labels={[pair.a.label, pair.b.label]} prefs={prefs} />}
    </div>
  )
}

function coverage(s: Statistics) {
  return s.days_total ? s.days_with_data / s.days_total : 0
}

function Table({ a, b, labels, prefs }: { a: Statistics; b: Statistics; labels: [string, string]; prefs: ExplorerContext['prefs'] }) {
  const incomplete = [a, b].map((s, i) => ({ s, label: labels[i]! })).filter(({ s }) => s.days_with_data < s.days_total)
  const range = (s: Statistics) => `${formatLocalDate(s.from, prefs)} – ${formatLocalDate(s.to, prefs)}`
  const sources = [...(a.sources ?? []), ...(b.sources ?? [])].filter((s, i, all) => all.findIndex((x) => x.provider === s.provider) === i)
  const providers = useProviders()
  const differentBasis = a.provider && b.provider && (a.provider !== b.provider || a.classification !== b.classification)
  const basis = (s: Statistics) => `${providers.name(s.provider ?? '')} (${classificationLabel(s.classification).toLowerCase()})`
  // A period still running is shorter than the one it is compared with.
  const shorter = a.days_total !== b.days_total
  return (
    <Panel title={`${labels[0]} and ${labels[1]}`} description="Daily summaries; the difference is the first period minus the second." footer={<Attribution sources={sources} />}>
      {shorter && (
        <Notice tone="warning" className="mb-3">
          {labels[0]} covers {a.days_total} {a.days_total === 1 ? 'day' : 'days'} and {labels[1]} {b.days_total}: compare means, lows and highs; totals and day counts are not comparable yet.
        </Notice>
      )}
      {incomplete.length > 0 && (
        <Notice tone="warning" className="mb-3">
          {incomplete.map(({ s, label }) => `${label} has data for ${s.days_with_data} of ${s.days_total} days`).join('; ')}. Totals and day counts are not comparable until both periods are complete; means cover only the days with data.
        </Notice>
      )}
      {differentBasis && (
        <Notice tone="neutral" className="mb-3">
          {labels[0]} is summarised from {basis(a)}, {labels[1]} from {basis(b)}; different sources can differ by themselves.
        </Notice>
      )}
      {/* eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- a scrolling region has to be reachable by keyboard */}
      <div role="region" aria-label="Period comparison" tabIndex={0} className="-mx-4 relative overflow-x-auto outline-none focus-visible:ring-[3px] focus-visible:ring-accent/25">
        <table className="w-full min-w-[34rem] border-collapse text-[13px]">
          <caption className="sr-only">
            {labels[0]} compared with {labels[1]}
          </caption>
          <thead>
            <tr className="border-b border-subtle text-left text-meta text-secondary">
              <th scope="col" className="px-4 py-2 font-medium">
                <span className="sr-only">Measure</span>
              </th>
              {[a, b].map((s, i) => (
                <th key={i} scope="col" className="px-3 py-2 text-right font-medium">
                  <span className="block text-primary">{labels[i]}</span>
                  <span className="block text-micro font-normal text-muted">{range(s)}</span>
                </th>
              ))}
              <th scope="col" className="px-4 py-2 text-right font-medium">
                Difference
              </th>
            </tr>
          </thead>
          <tbody>
            <tr className="border-b border-subtle">
              <th scope="row" className="px-4 py-1.5 text-left font-normal text-secondary">
                Days with data
              </th>
              {[a, b].map((s, i) => (
                <td key={i} className={cn('px-3 py-1.5 text-right font-mono tabular', coverage(s) < 1 ? 'text-warning-fg' : 'text-primary')}>
                  {s.days_with_data} / {s.days_total}
                </td>
              ))}
              <td className="px-4 py-1.5 text-right text-muted">{MISSING}</td>
            </tr>
            {LINES.map((l) => {
              const x = l.get(a)
              const y = l.get(b)
              if (!isValue(x.v) && !isValue(y.v)) return null
              const diff = isValue(x.v) && isValue(y.v) ? x.v - y.v : undefined
              const unit = x.unit || y.unit
              return (
                <tr key={l.label} className="border-b border-subtle last:border-b-0">
                  <th scope="row" className="px-4 py-1.5 text-left font-normal text-secondary">
                    {l.label}
                  </th>
                  {[x, y].map((c, i) => (
                    <td key={i} className="px-3 py-1.5 text-right">
                      <span className={cn('font-mono tabular', isValue(c.v) ? 'text-primary' : 'text-muted')}>{l.count ? (isValue(c.v) ? String(c.v) : MISSING) : formatValue(c.v, c.unit)}</span>
                      {c.when && <span className="block text-micro text-muted">{formatDayMonth(c.when)}</span>}
                    </td>
                  ))}
                  <td className={cn('px-4 py-1.5 text-right font-mono tabular', diff === undefined ? 'text-muted' : 'text-primary')}>
                    {diff === undefined ? MISSING : formatValue(diff, l.count ? '' : unit, { signed: true, decimals: l.count ? 0 : undefined })}
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
    </Panel>
  )
}
