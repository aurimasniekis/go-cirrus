import * as React from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { ArrowUpRight, Download, MapPin } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { Input, NativeSelect } from '@/components/ui/input'
import { Segmented } from '@/components/ui/segmented'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { LocationSelect } from '@/features/weather/LocationSelect'
import { localDate } from '@/features/weather/format'
import { useLocations } from '@/features/weather/hooks'
import { apiURL } from '@/lib/api/client'
import { locationQuery, providersQuery, providerTypesQuery } from '@/lib/api/queries'
import type { Location, Preferences } from '@/lib/api/types'
import { AccuracyPanel } from './AccuracyPanel'
import { ComparisonPanel } from './ComparisonPanel'
import { CLASSIFICATIONS, UNITS, VIEWS, type HistoryFilters, type View } from './filters'
import { MetricPicker } from './MetricPicker'
import { ObservationsPanel } from './ObservationsPanel'
import { defaultResolution, hourlyAllowed, MAX_HOURLY_DAYS, RANGES, resolveRange, type Period, type RangePreset } from './range'

/** What every panel of the explorer is given. */
export interface ExplorerContext {
  location: Location
  filters: HistoryFilters
  set: (patch: Partial<HistoryFilters>) => void
  period: Period
  resolution: 'hourly' | 'daily'
  /** Local date of today at the location. */
  today: string
  prefs: Preferences | undefined
  embedded: boolean
}

/** Providers whose data can appear in the history: those that observe, model the present or have archives. */
const HISTORY_CAPS = ['current_observation', 'current_modeled', 'historical_observations', 'historical_modeled']

/**
 * HistoryView explores the past weather of a location: what was measured or
 * modeled, summaries, charts and the rows, two periods side by side, and how
 * good each provider's forecasts were. The page keeps its filters in the
 * address; an embedded explorer keeps them in itself.
 */
export function HistoryView({ filters, set, embedded = false, fixedLocation }: { filters: HistoryFilters; set: (patch: Partial<HistoryFilters>) => void; embedded?: boolean; fixedLocation?: string }) {
  const locations = useLocations()
  const ref = fixedLocation ?? filters.location ?? locations.primary?.slug
  const fromList = locations.data?.find((l) => l.slug === ref || l.id === ref)
  // A location that is not in the saved list (removed, or named by ID) is read by itself.
  const one = useQuery({ ...locationQuery(ref ?? ''), enabled: !!ref && !!locations.data && !fromList })
  const location = fromList ?? one.data?.data

  if (locations.isPending || (ref && !location && one.isPending && !fromList && locations.data)) return <Skeleton className="h-96" />
  if (locations.isError) return <ErrorState title="The locations could not be loaded" error={locations.error} onRetry={() => void locations.refetch()} />
  if (!ref)
    return (
      <EmptyState
        icon={MapPin}
        title="No locations yet"
        description="History is collected for saved locations. Add one to start."
        action={
          <Button asChild variant="primary">
            <Link to="/locations">Go to Locations</Link>
          </Button>
        }
      />
    )
  if (!location) return <ErrorState title="This location could not be loaded" error={one.error} onRetry={() => void one.refetch()} />
  return <Explorer location={location} locations={locations.data} filters={filters} set={set} embedded={embedded} prefs={locations.prefs} />
}

function Explorer({
  location,
  locations,
  filters,
  set,
  embedded,
  prefs,
}: {
  location: Location
  locations: Location[] | undefined
  filters: HistoryFilters
  set: (patch: Partial<HistoryFilters>) => void
  embedded: boolean
  prefs: Preferences | undefined
}) {
  const today = localDate(new Date(), location.timezone)
  const range: RangePreset = filters.range ?? (embedded ? '7d' : '7d')
  const period = resolveRange(range, today, filters.from, filters.to)
  const canHourly = hourlyAllowed(period)
  const resolution = filters.resolution === 'hourly' && !canHourly ? 'daily' : (filters.resolution ?? defaultResolution(period))
  const view: View = filters.view ?? 'observations'
  const ctx: ExplorerContext = { location, filters, set, period, resolution, today, prefs, embedded }

  return (
    <div className="flex flex-col gap-4">
      <FilterBar ctx={ctx} locations={locations} canHourly={canHourly} range={range} />
      <Tabs value={view} onValueChange={(v) => set({ view: v === 'observations' ? undefined : (v as View) })}>
        <div className="flex items-end justify-between gap-4 border-b border-subtle">
          <TabsList className="border-b-0">
            {VIEWS.map((v) => (
              <TabsTrigger key={v.value} value={v.value}>
                {v.label}
              </TabsTrigger>
            ))}
          </TabsList>
          <Link
            to="/locations/$id"
            params={{ id: location.slug }}
            search={{ tab: 'forecast' } as never}
            className="mb-2 hidden shrink-0 items-center gap-1 text-meta text-muted hover:text-primary sm:inline-flex"
          >
            Historical forecasts <ArrowUpRight className="size-3.5" aria-hidden="true" />
          </Link>
        </div>
        <TabsContent value="observations">
          <ObservationsPanel ctx={ctx} />
        </TabsContent>
        <TabsContent value="compare">
          <ComparisonPanel ctx={ctx} />
        </TabsContent>
        <TabsContent value="accuracy">
          <AccuracyPanel ctx={ctx} />
        </TabsContent>
      </Tabs>
    </div>
  )
}

function FilterBar({ ctx, locations, canHourly, range }: { ctx: ExplorerContext; locations: Location[] | undefined; canHourly: boolean; range: RangePreset }) {
  const { filters, set, period, resolution, location, embedded } = ctx
  const providers = useQuery(providersQuery)
  const types = useQuery(providerTypesQuery)
  const historic = (providers.data ?? []).filter((p) => {
    const t = types.data?.find((x) => x.type === p.type)
    return !t || (t.capabilities ?? []).some((c) => HISTORY_CAPS.includes(c.capability))
  })
  const id = React.useId()
  const showsMetrics = (filters.view ?? 'observations') === 'observations'
  return (
    <div className="flex flex-col gap-2.5" role="group" aria-label="Filters">
      <div className="flex flex-wrap items-center gap-2">
        {!embedded && <LocationSelect aria-label="Location" locations={locations} value={location.slug} onChange={(slug) => set({ location: slug })} className="w-full sm:w-48" />}
        <Segmented
          label="Period"
          size="md"
          value={range}
          onValueChange={(r) => (r === 'custom' ? set({ range: r, from: period.from, to: period.to }) : set({ range: r, from: undefined, to: undefined }))}
          options={RANGES.map((r) => ({ value: r.value, label: r.value === 'custom' ? 'Custom' : r.value }))}
          className="max-w-full relative overflow-x-auto"
        />
        {range === 'custom' && (
          <div className="flex items-center gap-1.5">
            <label htmlFor={`${id}-from`} className="sr-only">
              From
            </label>
            <Input id={`${id}-from`} type="date" value={period.from} max={ctx.today} onChange={(e) => e.target.value && set({ from: e.target.value })} className="w-36 tabular" />
            <span aria-hidden="true" className="text-muted">
              –
            </span>
            <label htmlFor={`${id}-to`} className="sr-only">
              To
            </label>
            <Input id={`${id}-to`} type="date" value={period.to} max={ctx.today} onChange={(e) => e.target.value && set({ to: e.target.value })} className="w-36 tabular" />
          </div>
        )}
        {showsMetrics && (
          <Segmented
            label="Resolution"
            value={resolution}
            onValueChange={(r) => set({ resolution: r })}
            options={[
              { value: 'hourly', label: 'Hourly', disabled: !canHourly },
              { value: 'daily', label: 'Daily' },
            ]}
          />
        )}
      </div>
      {showsMetrics && (
        <div className="flex flex-wrap items-center gap-2">
          <NativeSelect aria-label="Provider" value={filters.provider ?? ''} onChange={(e) => set({ provider: e.target.value || undefined })} className="w-full sm:w-44">
            <option value="">All providers</option>
            {historic.map((p) => (
              <option key={p.id} value={p.slug}>
                {p.name}
              </option>
            ))}
          </NativeSelect>
          <NativeSelect
            aria-label="Classification"
            value={filters.classification ?? ''}
            onChange={(e) => set({ classification: (e.target.value || undefined) as HistoryFilters['classification'] })}
            className="w-full sm:w-52"
          >
            <option value="">Measured and modeled</option>
            {CLASSIFICATIONS.map((c) => (
              <option key={c.value} value={c.value}>
                {c.label}
              </option>
            ))}
          </NativeSelect>
          <MetricPicker resolution={resolution} value={filters.metrics ?? []} onChange={(m) => set({ metrics: m.length ? m : undefined })} />
          <NativeSelect aria-label="Units" value={filters.units ?? ''} onChange={(e) => set({ units: (e.target.value || undefined) as HistoryFilters['units'] })} className="w-full sm:w-40">
            <option value="">Configured units</option>
            {UNITS.map((u) => (
              <option key={u.value} value={u.value}>
                {u.label}
              </option>
            ))}
          </NativeSelect>
          <ExportMenu ctx={ctx} />
        </div>
      )}
      {showsMetrics && !canHourly && filters.resolution === 'hourly' && (
        <p className="text-meta font-normal text-muted">Hourly rows cover at most {MAX_HOURLY_DAYS} days; this period is shown by day.</p>
      )}
    </div>
  )
}

/** ExportMenu downloads the rows as shown (period, resolution, provider, metrics, units), with the attribution of every source. */
function ExportMenu({ ctx }: { ctx: ExplorerContext }) {
  const { location, period, resolution, filters } = ctx
  const href = (format: 'csv' | 'json') =>
    apiURL(`/locations/${encodeURIComponent(location.slug)}/export`, {
      format,
      resolution,
      from: period.from,
      to: period.to,
      units: filters.units,
      provider: filters.provider,
      metrics: filters.metrics?.join(','),
    })
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button className="sm:ml-auto">
          <Download aria-hidden="true" /> Export
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuLabel>
          {resolution === 'hourly' ? 'Hourly' : 'Daily'} rows, {period.from} – {period.to}
        </DropdownMenuLabel>
        <DropdownMenuItem asChild>
          <a href={href('csv')} download>
            CSV (attribution as comments)
          </a>
        </DropdownMenuItem>
        <DropdownMenuItem asChild>
          <a href={href('json')} download>
            JSON
          </a>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

/** HistoryExplorer is the history of one location for its own page: no location picker, filters kept in itself. */
export function HistoryExplorer({ location, embedded = true }: { location: string; embedded?: boolean }) {
  const [filters, setFilters] = React.useState<HistoryFilters>({})
  const set = React.useCallback((patch: Partial<HistoryFilters>) => setFilters((f) => ({ ...f, ...patch })), [])
  return <HistoryView filters={filters} set={set} embedded={embedded} fixedLocation={location} />
}
