import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { MapPin, RadioTower, Map as MapIcon } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { providerSitesQuery } from '@/lib/api/queries'
import type { Binding, Location, Provider, Site } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { formatDistance } from '@/features/weather/format'
import { useLocationWrites } from './save'

const KIND = {
  station: { label: 'Station', icon: RadioTower, hint: 'Measurements for current conditions and history' },
  place: { label: 'Forecast place', icon: MapPin, hint: 'The point the provider forecasts for' },
  region: { label: 'Warning area', icon: MapIcon, hint: 'Area whose warnings apply' },
} as const

/**
 * Bindings lists the station, forecast place and warning areas each provider
 * uses for this location. Stations and places can be chosen by hand; an
 * automatic choice is the nearest one.
 */
export function Bindings({ location, etag, providers, canManage }: { location: Location; etag: string; providers: Provider[]; canManage: boolean }) {
  const [picking, setPicking] = React.useState<{ provider: Provider; kind: 'station' | 'place'; current?: Binding }>()
  const { bind } = useLocationWrites(location, etag)
  const list = [...(location.bindings ?? [])].sort((a, b) => a.provider.localeCompare(b.provider) || a.kind.localeCompare(b.kind) || a.name.localeCompare(b.name))
  if (list.length === 0)
    return <EmptyState icon={MapPin} title="No stations or places bound" description="Providers that report from stations or forecast places bind the nearest ones when the location is created." className="py-8" />
  const name = (slug: string) => providers.find((p) => p.slug === slug)?.name ?? slug

  return (
    <>
      <ul className="flex flex-col divide-y divide-subtle rounded-lg border border-subtle bg-surface">
        {list.map((b) => {
          const k = KIND[b.kind]
          const Icon = k.icon
          const provider = providers.find((p) => p.id === b.provider_id)
          const editable = canManage && b.kind !== 'region' && !!provider
          return (
            <li key={`${b.provider_id}-${b.kind}-${b.code}`} className="flex flex-wrap items-center gap-x-3 gap-y-1 px-3 py-2">
              <Icon aria-hidden="true" className="size-4 shrink-0 text-muted" />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                  <span className="truncate text-[13px] font-medium text-primary">{b.name || b.code}</span>
                  <span className="font-mono text-micro text-muted">{b.code}</span>
                  <Badge tone={b.auto ? 'neutral' : 'accent'}>{b.auto ? 'Automatic' : 'Chosen'}</Badge>
                </div>
                <p className="text-meta font-normal text-muted">
                  {name(b.provider)} · {k.label}
                  {b.distance_m !== undefined && <> · {formatDistance(b.distance_m)} away</>}
                </p>
              </div>
              {editable && (
                <div className="flex items-center gap-1.5">
                  {!b.auto && (
                    <Button size="sm" variant="ghost" disabled={bind.isPending} onClick={() => bind.mutate({ provider: b.provider, kind: b.kind, code: '' })}>
                      Use automatic
                    </Button>
                  )}
                  <Button size="sm" onClick={() => setPicking({ provider: provider!, kind: b.kind as 'station' | 'place', current: b })}>
                    Change…
                  </Button>
                </div>
              )}
            </li>
          )
        })}
      </ul>
      {picking && (
        <SitePicker
          location={location}
          provider={picking.provider}
          kind={picking.kind}
          current={picking.current}
          busy={bind.isPending}
          onClose={() => setPicking(undefined)}
          onPick={(s) =>
            bind.mutate(
              { provider: picking.provider.slug, kind: picking.kind, code: s.code },
              {
                onSuccess: () => setPicking(undefined),
              },
            )
          }
        />
      )}
    </>
  )
}

function SitePicker({
  location,
  provider,
  kind,
  current,
  busy,
  onClose,
  onPick,
}: {
  location: Location
  provider: Provider
  kind: 'station' | 'place'
  current?: Binding
  busy: boolean
  onClose: () => void
  onPick: (s: Site) => void
}) {
  const q = useQuery(providerSitesQuery(provider.id, { near: true, latitude: location.latitude, longitude: location.longitude, kind, limit: 20 }))
  const [chosen, setChosen] = React.useState<string>(current?.code ?? '')
  const site = q.data?.find((s) => s.code === chosen)
  const label = KIND[kind].label.toLowerCase()
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        title={`Choose a ${label}`}
        description={`${provider.name} ${label}s nearest to ${location.name}. ${KIND[kind].hint}.`}
        footer={
          <>
            <Button variant="ghost" onClick={onClose}>
              Cancel
            </Button>
            <Button variant="primary" disabled={!site || site.code === current?.code || busy} onClick={() => site && onPick(site)}>
              {busy ? 'Saving…' : `Use this ${label}`}
            </Button>
          </>
        }
      >
        {q.isPending && <Skeleton className="h-48" />}
        {q.isError && <ErrorState title={`The ${label}s could not be loaded`} error={q.error} onRetry={() => void q.refetch()} />}
        {q.data && q.data.length === 0 && <EmptyState icon={MapPin} title={`No ${label}s found`} className="py-8" />}
        {q.data && q.data.length > 0 && (
          <fieldset className="max-h-80 overflow-y-auto rounded-md border border-subtle">
            <legend className="sr-only">{KIND[kind].label}</legend>
            {q.data.map((s) => (
              <label
                key={s.code}
                className={cn('flex cursor-pointer items-center gap-3 border-b border-subtle px-3 py-2 last:border-b-0 hover:bg-surface-hover', chosen === s.code && 'bg-accent-soft')}
              >
                <input type="radio" name="site" value={s.code} checked={chosen === s.code} onChange={() => setChosen(s.code)} className="accent-accent-solid" />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[13px] text-primary">
                    {s.name}
                    {s.code === current?.code && <span className="ml-1.5 text-micro text-muted">(current)</span>}
                  </span>
                  <span className="block font-mono text-micro text-muted">{s.code}</span>
                </span>
                <span className="font-mono text-meta whitespace-nowrap text-secondary tabular">{formatDistance(s.distance_m)}</span>
              </label>
            ))}
          </fieldset>
        )}
      </DialogContent>
    </Dialog>
  )
}
