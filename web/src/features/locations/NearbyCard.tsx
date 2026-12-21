import { useQuery } from '@tanstack/react-query'
import { ArrowDown, ArrowUp, Route, Waves } from 'lucide-react'
import { Card } from '@/components/ui/card'
import { ErrorState, Skeleton } from '@/components/ui/feedback'
import { RelativeTime } from '@/components/ui/time'
import { nearbyQuery } from '@/lib/api/queries'
import type { Location, Nearby, NearbySensor } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { WindArrow } from '@/features/weather/icons'
import { formatValue, isValue, MISSING } from '@/features/weather/format'
import { Attribution } from '@/features/weather/providers'
import { FreshnessBadge } from '@/features/weather/status'

const RADIUS_KM = 10

/** Road surface states that make a road slippery. */
const SLIPPERY = new Set(['ice', 'frost', 'snow', 'slush'])

const SURFACE: Record<string, string> = { dry: 'Dry', damp: 'Damp', wet: 'Wet', slush: 'Slush', snow: 'Snow', ice: 'Ice', frost: 'Frost' }
const PRECIPITATION: Record<string, string> = {
  none: 'No precipitation',
  rain: 'Rain',
  showers: 'Showers',
  drizzle: 'Drizzle',
  sleet: 'Sleet',
  snow: 'Snow',
  hail: 'Hail',
  fog: 'Fog',
}

/**
 * NearbyCard shows what sensors near a location read: road weather stations
 * (the road's surface) and river gauges (the river's level). They are extra
 * local numbers, not the location's own weather, and the card says so.
 * Nothing is shown when no provider of such sensors is set up.
 */
export function NearbyCard({ location, compact }: { location: Location; compact?: boolean }) {
  const q = useQuery({ ...nearbyQuery(location.slug, RADIUS_KM), retry: false })
  if (q.isPending) return <Skeleton className="h-32" />
  if (q.isError) return <ErrorState title="Nearby readings could not be loaded" error={q.error} onRetry={() => void q.refetch()} />
  const data = q.data
  if ((data.sources ?? []).length === 0) return null
  const sensors = data.sensors ?? []
  const roads = sensors.filter((s) => s.kind === 'road').slice(0, compact ? 3 : 5)
  const rivers = sensors.filter((s) => s.kind === 'river').slice(0, compact ? 2 : 5)
  return (
    <Card className="p-4">
      <div className="mb-1 flex items-baseline justify-between gap-2">
        <h2 className="text-section text-primary">Nearby roads and rivers</h2>
        <span className="text-meta text-muted">within {RADIUS_KM} km</span>
      </div>
      <p className="mb-3 text-meta text-muted">What sensors near this place measure: the road or the river, not the weather here.</p>
      {roads.length === 0 && rivers.length === 0 ? (
        <p className="py-2 text-[13px] text-muted">No road weather station or river gauge within {RADIUS_KM} km.</p>
      ) : (
        <div className="grid gap-4 lg:grid-cols-2">
          {roads.length > 0 && (
            <Group title="Roads" icon={<Route className="size-4" aria-hidden="true" />}>
              {roads.map((s) => (
                <RoadRow key={`${s.provider}/${s.code}`} sensor={s} units={data.units} />
              ))}
            </Group>
          )}
          {rivers.length > 0 && (
            <Group title="Rivers" icon={<Waves className="size-4" aria-hidden="true" />}>
              {rivers.map((s) => (
                <RiverRow key={`${s.provider}/${s.code}`} sensor={s} units={data.units} />
              ))}
            </Group>
          )}
        </div>
      )}
      <Attribution className="mt-3" sources={data.sources} />
    </Card>
  )
}

function Group({ title, icon, children }: { title: string; icon: React.ReactNode; children: React.ReactNode }) {
  return (
    <section aria-label={title} className="min-w-0">
      <h3 className="mb-1 flex items-center gap-1.5 text-meta font-medium text-secondary">
        {icon}
        {title}
      </h3>
      <ul className="divide-y divide-subtle">{children}</ul>
    </section>
  )
}

type Units = Nearby['units']

const val = (s: NearbySensor, units: Units, m: string, decimals?: number) => formatValue(s.values?.[m], units?.[m] ?? '', decimals === undefined ? {} : { decimals })

/** Where is the sensor's position from the location: "8.1 km SW". */
function Where({ sensor: s }: { sensor: NearbySensor }) {
  return (
    <span className="text-micro text-muted tabular">
      {(s.distance_m / 1000).toFixed(s.distance_m < 10_000 ? 1 : 0)} km {s.direction}
    </span>
  )
}

function When({ sensor: s }: { sensor: NearbySensor }) {
  if (!s.time) return <span className="text-micro text-muted">No reading yet</span>
  return (
    <span className="flex items-center gap-1 text-micro text-muted">
      <RelativeTime value={s.time} />
      <FreshnessBadge freshness={s.freshness} quiet />
    </span>
  )
}

/** stateText is Cirrus's word for a state, or the provider's own text when Cirrus has none. */
function StateText({ state, labels }: { state?: { code?: string; text: string }; labels: Record<string, string> }) {
  if (!state) return null
  const known = state.code ? labels[state.code] : undefined
  return known ? <span title={state.text}>{known}</span> : <span lang="lt">{state.text}</span>
}

function RoadRow({ sensor: s, units }: { sensor: NearbySensor; units: Units }) {
  const surface = s.states?.road_surface
  const slippery = !!surface?.code && SLIPPERY.has(surface.code)
  const surfaceTemp = s.values?.road_surface_temperature
  const freezing = isValue(surfaceTemp) && surfaceTemp <= 0
  const dir = s.values?.wind_direction
  return (
    <li className="flex items-start gap-3 py-2 text-[13px]">
      <div className="min-w-0 flex-1">
        <p className="truncate font-medium text-primary" title={s.detail ?? s.name}>
          {s.name}
        </p>
        <p className="truncate text-micro text-muted">{s.detail}</p>
        <p className="mt-0.5 flex flex-wrap items-center gap-x-2">
          <Where sensor={s} />
          <When sensor={s} />
        </p>
      </div>
      <dl className="grid shrink-0 grid-cols-[auto_auto] gap-x-2 gap-y-0.5 text-right whitespace-nowrap">
        <dt className="self-center text-micro text-muted">Surface</dt>
        <dd className={cn('text-[15px] font-medium tabular', freezing ? 'text-chart-cold' : 'text-primary')}>
          {val(s, units, 'road_surface_temperature')}
          {surface && (
            <span className={cn('ml-1.5 rounded px-1.5 py-0.5 text-micro font-medium', slippery ? 'bg-warning-soft text-warning-fg' : 'bg-elevated text-secondary')}>
              <StateText state={surface} labels={SURFACE} />
            </span>
          )}
        </dd>
        <dt className="text-micro text-muted">Air</dt>
        <dd className="text-micro text-secondary tabular">{val(s, units, 'temperature')}</dd>
        {isValue(s.values?.road_friction) && (
          <>
            <dt className="text-micro text-muted">Friction</dt>
            <dd className="text-micro text-secondary tabular">{val(s, units, 'road_friction', 2)}</dd>
          </>
        )}
        {isValue(s.values?.visibility) && (
          <>
            <dt className="text-micro text-muted">Visibility</dt>
            <dd className="text-micro text-secondary tabular">{val(s, units, 'visibility')}</dd>
          </>
        )}
        {isValue(s.values?.wind_speed) && (
          <>
            <dt className="text-micro text-muted">Wind</dt>
            <dd className="flex items-center justify-end gap-1 text-micro text-secondary tabular">
              {isValue(dir) && <WindArrow from={dir} className="size-3" decorative />}
              {val(s, units, 'wind_speed')}
            </dd>
          </>
        )}
        {s.states?.precipitation && s.states.precipitation.code !== 'none' && (
          <dd className="col-span-2 text-micro text-secondary">
            <StateText state={s.states.precipitation} labels={PRECIPITATION} />
          </dd>
        )}
      </dl>
    </li>
  )
}

function RiverRow({ sensor: s, units }: { sensor: NearbySensor; units: Units }) {
  const change = s.change_24h?.water_level
  return (
    <li className="flex items-start gap-3 py-2 text-[13px]">
      <div className="min-w-0 flex-1">
        <p className="truncate font-medium text-primary">{s.detail || s.name}</p>
        <p className="truncate text-micro text-muted">{s.detail ? s.name : ''}</p>
        <p className="mt-0.5 flex flex-wrap items-center gap-x-2">
          <Where sensor={s} />
          <When sensor={s} />
        </p>
      </div>
      <dl className="grid shrink-0 grid-cols-[auto_auto] gap-x-2 gap-y-0.5 text-right whitespace-nowrap">
        <dt className="sr-only">Water level</dt>
        <dd className="col-span-2 text-[15px] font-medium text-primary tabular" title="Against the zero of the station's gauge, not above sea level">
          {val(s, units, 'water_level')}
        </dd>
        <dt className="text-micro text-muted">24 h</dt>
        <dd className={cn('flex items-center justify-end gap-0.5 text-micro tabular', isValue(change) && change > 0 ? 'text-chart-precip' : 'text-secondary')}>
          {isValue(change) ? (
            <>
              {change > 0 ? <ArrowUp className="size-3" aria-hidden="true" /> : change < 0 ? <ArrowDown className="size-3" aria-hidden="true" /> : null}
              <span className="sr-only">{change > 0 ? 'rose' : change < 0 ? 'fell' : 'unchanged'}</span>
              {formatValue(Math.abs(change), units?.water_level ?? '')}
            </>
          ) : (
            MISSING
          )}
        </dd>
        <dt className="text-micro text-muted">Water</dt>
        <dd className="text-micro text-secondary tabular">{val(s, units, 'water_temperature')}</dd>
      </dl>
    </li>
  )
}
