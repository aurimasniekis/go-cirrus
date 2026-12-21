import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { ChartLine } from 'lucide-react'
import type { ChartColor } from '@/components/charts/colors'
import { ChartLegend, TimeChart, type ChartBand, type ChartSeries } from '@/components/charts/TimeChart'
import { DataTable, type Column, type Sort } from '@/components/ui/data-table'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { Notice } from '@/components/ui/notice'
import { dateAxis, timeAxis } from '@/features/weather/chart'
import { ConditionIcon, conditionLabel } from '@/features/weather/conditions'
import { classificationLabel, formatDateTimeIn, formatLocalDate, formatValue, isMeasured, metricLabel, MISSING } from '@/features/weather/format'
import { Attribution, sourceName, useProviders } from '@/features/weather/providers'
import { ClassificationChip } from '@/features/weather/status'
import { historyQuery, statisticsQuery } from '@/lib/api/queries'
import type { HistoryRow, Statistics } from '@/lib/api/types'
import { formatDayMonth } from '@/features/weather/format'
import { cn } from '@/lib/utils'
import type { ExplorerContext } from './HistoryExplorer'
import { Panel, StatTile } from './parts'
import { missingRanges } from './range'
import { align, conditionCounts, groupRows, hasMetric, rowTime, timeGrid, type Group } from './series'

/** Statistics asked for, beside the counts of days. */
const STAT_METRICS = ['temperature_mean', 'temperature_min', 'temperature_max', 'precipitation_sum', 'wind_gust_max', 'wind_speed_max', 'snowfall_sum', 'humidity_mean']

/** Columns of the table when no measurements are chosen. */
const DEFAULT_COLUMNS = {
  hourly: ['temperature', 'apparent_temperature', 'humidity', 'precipitation', 'wind_speed', 'wind_gust', 'wind_direction', 'pressure_msl', 'snow_depth'],
  daily: ['temperature_min', 'temperature_max', 'temperature_mean', 'precipitation_sum', 'wind_speed_max', 'wind_gust_max', 'humidity_mean', 'pressure_mean'],
}

interface ChartDef {
  id: string
  title: string
  /** Lines, in order. */
  lines?: { metric: string; label?: string; thin?: boolean }[]
  /** Daily range: upper and lower edge, drawn thin with the band between. */
  band?: { upper: string; lower: string }
  bars?: string
  yMin?: number
  yMax?: number
  yMinSpan?: number
  height?: number
}

const CHARTS: Record<'hourly' | 'daily', ChartDef[]> = {
  hourly: [
    { id: 'temperature', title: 'Temperature', lines: [{ metric: 'temperature' }], yMinSpan: 4 },
    { id: 'precipitation', title: 'Precipitation', bars: 'precipitation', yMin: 0, yMinSpan: 1, height: 130 },
    { id: 'wind', title: 'Wind', lines: [{ metric: 'wind_speed', label: 'speed' }, { metric: 'wind_gust', label: 'gusts', thin: true }], yMin: 0, yMinSpan: 4 },
    { id: 'humidity', title: 'Humidity', lines: [{ metric: 'humidity' }], yMin: 0, yMax: 100, height: 130 },
    { id: 'pressure', title: 'Pressure', lines: [{ metric: 'pressure_msl' }], yMinSpan: 10, height: 130 },
  ],
  daily: [
    { id: 'temperature', title: 'Temperature', band: { upper: 'temperature_max', lower: 'temperature_min' }, lines: [{ metric: 'temperature_mean', label: 'mean' }], yMinSpan: 4 },
    { id: 'precipitation', title: 'Precipitation', bars: 'precipitation_sum', yMin: 0, yMinSpan: 2, height: 130 },
    { id: 'wind', title: 'Wind', lines: [{ metric: 'wind_speed_max', label: 'max speed' }, { metric: 'wind_gust_max', label: 'max gusts', thin: true }], yMin: 0, yMinSpan: 4 },
    { id: 'humidity', title: 'Humidity', lines: [{ metric: 'humidity_mean' }], yMin: 0, yMax: 100, height: 130 },
    { id: 'pressure', title: 'Pressure', lines: [{ metric: 'pressure_mean' }], yMinSpan: 10, height: 130 },
  ],
}

const chartMetrics = (c: ChartDef) => [...(c.lines ?? []).map((l) => l.metric), ...(c.band ? [c.band.upper, c.band.lower] : []), ...(c.bars ? [c.bars] : [])]

export function ObservationsPanel({ ctx }: { ctx: ExplorerContext }) {
  const { location, filters, period, resolution } = ctx
  const classification = filters.classification ? [filters.classification] : undefined
  const history = useQuery(
    historyQuery(location.id, {
      from: period.from,
      to: period.to,
      resolution,
      provider: filters.provider,
      metrics: filters.metrics,
      classification,
      units: filters.units,
    }),
  )
  const stats = useQuery(statisticsQuery(location.id, { from: period.from, to: period.to, provider: filters.provider, units: filters.units, metrics: STAT_METRICS }))

  const rows = React.useMemo(() => {
    let r = history.data?.rows ?? []
    // Daily summaries are not filtered by the server; the classification still applies.
    if (filters.classification) r = r.filter((x) => x.classification === filters.classification)
    if (filters.range === '24h' && resolution === 'hourly') {
      const since = Date.now() - 24 * 3_600_000
      r = r.filter((x) => rowTime(x) >= since)
    }
    return r
  }, [history.data, filters.classification, filters.range, resolution])

  return (
    <div className="flex flex-col gap-4">
      <Summary stats={stats.data} pending={stats.isPending} error={stats.isError ? stats.error : undefined} retry={() => void stats.refetch()} ctx={ctx} />
      {history.isPending && <Skeleton className="h-72" />}
      {history.isError && !history.data && <ErrorState title="The history could not be loaded" error={history.error} onRetry={() => void history.refetch()} />}
      {history.data && rows.length === 0 && (
        <EmptyState
          icon={ChartLine}
          title="Nothing was collected for this period."
          description="Cirrus keeps observations from the time a location is added. Older data can be fetched with a backfill from the location’s Sources tab."
        />
      )}
      {history.data && rows.length > 0 && (
        <div className={cn('flex flex-col gap-4 transition-opacity', history.isPlaceholderData && 'opacity-60')} aria-busy={history.isFetching || undefined}>
          <Charts ctx={ctx} rows={rows} units={history.data.units} sources={history.data.sources} />
          <Conditions rows={rows} resolution={resolution} />
          <RowsTable ctx={ctx} rows={rows} units={history.data.units} />
        </div>
      )}
    </div>
  )
}

// ---- Summary -------------------------------------------------------------------

function Summary({ stats, pending, error, retry, ctx }: { stats?: Statistics; pending: boolean; error?: unknown; retry: () => void; ctx: ExplorerContext }) {
  const providers = useProviders()
  if (pending) return <Skeleton className="h-40" />
  if (error) return <ErrorState title="The summary could not be loaded" error={error} onRetry={retry} className="py-6" />
  if (!stats) return null
  const s = (m: string) => stats.stats?.find((x) => x.metric === m)
  const v = (m: string, k: 'mean' | 'min' | 'max' | 'sum') => {
    const st = s(m)
    return formatValue(st?.[k], st?.unit ?? '')
  }
  const on = (m: string, k: 'min_date' | 'max_date') => (s(m)?.[k] ? `on ${formatDayMonth(s(m)![k]!)}` : undefined)
  const count = (k: string) => (stats.days_with_data ? (stats.counts?.[k] ?? 0) : undefined)
  const missing = missingRanges(stats.missing_dates ?? [])
  const covered = stats.days_total ? stats.days_with_data / stats.days_total : 0
  const basis = stats.provider ? `${providers.name(stats.provider)}, ${classificationLabel(stats.classification).toLowerCase()}` : undefined
  return (
    <Panel
      title="Summary"
      description={
        <>
          {formatLocalDate(ctx.period.from, ctx.prefs)} – {formatLocalDate(ctx.period.to, ctx.prefs)}
          {basis && <> · daily summaries of {basis}</>}
        </>
      }
      footer={<Attribution sources={stats.sources} />}
    >
      <dl className="grid grid-cols-2 gap-2 sm:grid-cols-3 lg:grid-cols-6">
        <StatTile label="Mean temperature" value={v('temperature_mean', 'mean')} sub={`${formatValue(s('temperature_mean')?.days, '', { decimals: 0 })} days`} />
        <StatTile label="Lowest" value={v('temperature_min', 'min')} sub={on('temperature_min', 'min_date')} />
        <StatTile label="Highest" value={v('temperature_max', 'max')} sub={on('temperature_max', 'max_date')} />
        <StatTile label="Precipitation" value={v('precipitation_sum', 'sum')} sub={count('wet_days') === undefined ? undefined : `${count('wet_days')} wet days (≥ 1 mm)`} />
        <StatTile label="Strongest gust" value={v('wind_gust_max', 'max')} sub={on('wind_gust_max', 'max_date')} />
        <StatTile
          label="Coverage"
          value={stats.days_total ? `${stats.days_with_data} / ${stats.days_total} days` : MISSING}
          sub={stats.days_total ? `${Math.round(covered * 100)}% of the period` : undefined}
          tone={stats.days_total && covered < 0.9 ? 'warning' : undefined}
        />
      </dl>
      <div className="mt-2.5 flex flex-wrap gap-x-4 gap-y-1 text-meta font-normal text-secondary">
        {(
          [
            ['frost_days', 'Frost days', 'minimum below 0 °C'],
            ['ice_days', 'Ice days', 'maximum below 0 °C'],
            ['warm_days', 'Warm days', 'maximum ≥ 25 °C'],
            ['hot_days', 'Hot days', 'maximum ≥ 30 °C'],
          ] as const
        ).map(([k, label, rule]) => (
          <span key={k} title={rule}>
            {label} <span className="font-mono text-primary tabular">{count(k) ?? MISSING}</span>
          </span>
        ))}
      </div>
      {missing.length > 0 && (
        <Notice tone="warning" className="mt-3">
          No summary for {stats.missing_dates?.length} {stats.missing_dates?.length === 1 ? 'day' : 'days'}:{' '}
          {missing
            .slice(0, 6)
            .map((r) => (r.from === r.to ? formatDayMonth(r.from) : `${formatDayMonth(r.from)} – ${formatDayMonth(r.to)}`))
            .join(', ')}
          {missing.length > 6 && ` and ${missing.length - 6} more`}. Averages and totals cover only the days with data.
        </Notice>
      )}
    </Panel>
  )
}

// ---- Charts --------------------------------------------------------------------

function groupLabel(g: Group, name: (slug: string) => string) {
  return `${name(g.provider)}`
}

function groupNote(g: Group) {
  return isMeasured(g.classification) ? 'measured' : `${classificationLabel(g.classification).toLowerCase()}, not a measurement`
}

function Charts({ ctx, rows, units, sources }: { ctx: ExplorerContext; rows: HistoryRow[]; units: Record<string, string>; sources: ExplorerContextSources }) {
  const { location, resolution, filters, period, prefs } = ctx
  const providers = useProviders()
  const groups = React.useMemo(() => groupRows(rows), [rows])
  const grid = React.useMemo(() => timeGrid(rows, resolution, resolution === 'daily' ? period : undefined), [rows, resolution, period])
  const [hidden, setHidden] = React.useState<Set<string>>(new Set())
  const axis = resolution === 'hourly' ? timeAxis(location.timezone, prefs) : dateAxis(location.timezone)
  const wanted = filters.metrics?.length ? new Set(filters.metrics) : undefined
  const charts = CHARTS[resolution].filter((c) => (!wanted || chartMetrics(c).some((m) => wanted.has(m))) && chartMetrics(c).some((m) => hasMetric(rows, m)))
  const color = (g: Group): ChartColor => providers.color(g.provider)

  if (charts.length === 0) return null
  const legend = groups.map((g) => ({ label: groupLabel(g, providers.name), note: groupNote(g), color: color(g), dashed: !isMeasured(g.classification), hidden: hidden.has(g.key) }))

  return (
    <Panel
      title="Charts"
      description={
        groups.length > 1
          ? 'Measured values (solid) and modeled ones (dashed) are kept apart: only measurements are ground truth.'
          : `${groups[0] ? `${providers.name(groups[0].provider)}, ${groupNote(groups[0])}` : ''}`
      }
      actions={
        groups.length > 1 ? (
          <ChartLegend
            items={legend}
            onToggle={(i) =>
              setHidden((h) => {
                const k = groups[i]!.key
                const n = new Set(h)
                if (n.has(k)) n.delete(k)
                else n.add(k)
                return n
              })
            }
          />
        ) : undefined
      }
      footer={<Attribution sources={sources} />}
    >
      <div className="grid gap-x-6 gap-y-4 xl:grid-cols-2">
        {charts.map((c) => {
          const series: ChartSeries[] = []
          const bands: ChartBand[] = []
          const unitOf = (m: string) => units[m] ?? ''
          const unit = unitOf(chartMetrics(c).find((m) => units[m]) ?? '')
          for (const g of groups) {
            const base = { color: color(g), dashed: !isMeasured(g.classification), hidden: hidden.has(g.key) }
            const name = groupLabel(g, providers.name)
            const multi = groups.length > 1
            if (c.band && hasMetric(g.rows, c.band.upper)) {
              const upper = series.push({ ...base, label: `${name} high`, width: 1, values: align(grid, g.rows, c.band.upper), format: (v) => formatValue(v, unitOf(c.band!.upper)) }) - 1
              const lower = series.push({ ...base, label: `${name} low`, width: 1, values: align(grid, g.rows, c.band.lower), format: (v) => formatValue(v, unitOf(c.band!.lower)) }) - 1
              bands.push({ upper, lower, color: isMeasured(g.classification) ? 'chart-temp-soft' : 'chart-band' })
            }
            for (const l of c.lines ?? []) {
              if (!hasMetric(g.rows, l.metric)) continue
              series.push({
                ...base,
                label: l.label ? `${name} ${l.label}` : name,
                width: l.thin ? 1 : 2,
                values: align(grid, g.rows, l.metric),
                format: (v) => formatValue(v, unitOf(l.metric)),
              })
            }
            if (c.bars && hasMetric(g.rows, c.bars)) {
              // Bars of two sources would hide each other; several sources are drawn as steps.
              series.push({
                ...base,
                label: name,
                kind: multi ? 'step' : 'bars',
                fill: multi ? undefined : 'chart-precip-soft',
                color: multi ? base.color : 'chart-precip',
                width: multi ? 1.5 : undefined,
                values: align(grid, g.rows, c.bars),
                format: (v) => formatValue(v, unitOf(c.bars!)),
              })
            }
          }
          if (series.length === 0) return null
          return (
            <div key={c.id} className="min-w-0">
              <h4 className="mb-1 text-meta text-secondary">
                {c.title}
                {unit && <span className="font-normal text-muted"> ({unit})</span>}
              </h4>
              <TimeChart
                label={`${c.title} at ${location.name}, ${period.from} to ${period.to}, ${resolution}`}
                times={grid}
                series={series}
                bands={bands}
                unit={unit}
                height={c.height ?? 170}
                yMin={c.yMin}
                yMax={c.yMax}
                yMinSpan={c.yMinSpan}
                formatValue={(v) => formatValue(v, unit)}
                syncKey={`history-${location.id}`}
                {...axis}
              />
            </div>
          )
        })}
      </div>
    </Panel>
  )
}

type ExplorerContextSources = import('@/lib/api/types').History['sources']

// ---- Conditions ----------------------------------------------------------------

function Conditions({ rows, resolution }: { rows: HistoryRow[]; resolution: 'hourly' | 'daily' }) {
  const counts = conditionCounts(rows)
  const total = counts.reduce((a, c) => a + c.count, 0)
  const unit = resolution === 'daily' ? 'days' : 'hours'
  return (
    <Panel title="Conditions" description={`How often each was reported, in ${unit}; every source counts`}>
      {counts.length === 0 ? (
        <p className="text-meta font-normal text-muted">No conditions were reported.</p>
      ) : (
        <ul className="grid gap-x-8 gap-y-1.5 sm:grid-cols-2 lg:grid-cols-3">
          {counts.map((c) => (
            <li key={c.condition} className="grid grid-cols-[1.25rem_6.5rem_minmax(0,1fr)_2.5rem] items-center gap-2 text-meta font-normal">
              <ConditionIcon condition={c.condition} className="size-5" />
              <span className="truncate text-secondary">{conditionLabel(c.condition)}</span>
              <span className="h-1.5 overflow-hidden rounded-full bg-surface-hover" aria-hidden="true">
                <span className="block h-full rounded-full bg-accent/70" style={{ width: `${Math.max(2, (c.count / total) * 100)}%` }} />
              </span>
              <span className="text-right font-mono text-primary tabular">
                {c.count}
                <span className="sr-only"> {unit}</span>
              </span>
            </li>
          ))}
        </ul>
      )}
    </Panel>
  )
}

// ---- Rows ----------------------------------------------------------------------

function RowsTable({ ctx, rows, units }: { ctx: ExplorerContext; rows: HistoryRow[]; units: Record<string, string> }) {
  const { location, resolution, filters, prefs } = ctx
  const providers = useProviders()
  const [sort, setSort] = React.useState<Sort>({ id: 'time', desc: true })
  const metrics = (filters.metrics?.length ? filters.metrics : DEFAULT_COLUMNS[resolution]).filter((m) => hasMetric(rows, m))

  const sorted = React.useMemo(() => {
    const key = (r: HistoryRow): number | string | undefined => {
      if (sort.id === 'time') return rowTime(r)
      if (sort.id === 'provider') return r.provider
      if (sort.id === 'classification') return r.classification
      if (sort.id === 'condition') return r.condition
      return r.values[sort.id]
    }
    return [...rows].sort((a, b) => {
      const x = key(a)
      const y = key(b)
      // Unknown values go last whichever way the column is sorted.
      if (x === undefined || y === undefined) return x === y ? 0 : x === undefined ? 1 : -1
      const c = typeof x === 'number' && typeof y === 'number' ? x - y : String(x).localeCompare(String(y))
      return sort.desc ? -c : c
    })
  }, [rows, sort])

  const columns: Column<HistoryRow>[] = [
    {
      id: 'time',
      header: resolution === 'daily' ? 'Date' : 'Time',
      sortable: true,
      width: resolution === 'daily' ? '7rem' : '8.5rem',
      cell: (r) => <span className="font-mono text-[12.5px] whitespace-nowrap text-primary tabular">{r.time ? formatDateTimeIn(r.time, location.timezone, prefs) : formatLocalDate(r.date, prefs)}</span>,
    },
    { id: 'provider', header: 'Source', sortable: true, from: 'md', cell: (r) => <span className="whitespace-nowrap">{sourceName({ provider: r.provider, provider_name: providers.name(r.provider), station: r.station })}</span> },
    { id: 'classification', header: 'Kind', sortable: true, width: '7rem', cell: (r) => <ClassificationChip classification={r.classification} /> },
    {
      id: 'condition',
      header: 'Condition',
      sortable: true,
      from: 'sm',
      cell: (r) =>
        r.condition ? (
          <span className="flex items-center gap-1.5 whitespace-nowrap">
            <ConditionIcon condition={r.condition} className="size-5" />
            {conditionLabel(r.condition)}
          </span>
        ) : (
          <span className="text-muted">{MISSING}</span>
        ),
    },
    ...metrics.map(
      (m): Column<HistoryRow> => ({
        id: m,
        header: units[m] ? `${metricLabel(m)} (${units[m]})` : metricLabel(m),
        width: '1%',
        sortable: true,
        align: 'right',
        cell: (r) => <span className={cn('font-mono text-[12.5px] tabular', r.values[m] === undefined ? 'text-muted' : 'text-primary')}>{formatValue(r.values[m], units[m] ?? '', { bare: true })}</span>,
      }),
    ),
    {
      id: 'quality',
      header: 'Quality',
      from: 'lg',
      cell: (r) =>
        resolution === 'daily' ? (
          r.coverage === undefined ? (
            <span className="text-muted">{MISSING}</span>
          ) : (
            <span className={cn('whitespace-nowrap tabular', r.coverage < 0.9 && 'text-warning-fg')} title="Share of the day the observations cover">
              {Math.round(r.coverage * 100)}% of day
            </span>
          )
        ) : r.revision && r.revision > 1 ? (
          <span className="whitespace-nowrap" title="The provider corrected this value">corrected {r.revision - 1}×</span>
        ) : (
          <span className="text-muted">{MISSING}</span>
        ),
    },
  ]

  return (
    <Panel title="Data" description={`${rows.length} ${resolution === 'daily' ? 'days' : 'rows'}; missing values are empty, never zero`}>
      <DataTable
        label={`${resolution === 'daily' ? 'Daily summaries' : 'Hourly observations'} of ${location.name}`}
        columns={columns}
        rows={sorted}
        rowId={(r) => `${r.provider}|${r.classification}|${r.station ?? ''}|${r.time ?? r.date}`}
        sort={sort}
        onSortChange={setSort}
        virtualHeight={rows.length > 40 ? '28rem' : undefined}
        rowHeight={34}
        className="-mx-4 rounded-none border-x-0 border-b-0"
      />
    </Panel>
  )
}
