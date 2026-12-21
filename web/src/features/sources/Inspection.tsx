import { RefreshCw } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { RelativeTime } from '@/components/ui/time'
import { api } from '@/lib/api/client'
import type { Current, Forecast, Job, Location, Provider, ProviderType, Source } from '@/lib/api/types'
import { formatDuration } from '@/lib/format'
import { useAppMutation } from '@/lib/mutation'
import { cn } from '@/lib/utils'
import { capabilityLabel, formatDistance } from '@/features/weather/format'
import { FreshnessBadge, HealthBadge } from '@/features/weather/status'

interface Role {
  label: string
  tone: 'success' | 'warning' | 'neutral' | 'accent'
  note?: string
}

/** rolesOf says what a provider does for the location right now: answers, fills in, stands by, or is skipped. */
function rolesOf(slug: string, current: Current | undefined, forecast: Forecast | undefined): { source: Source; what: string; role: Role }[] {
  const out: { source: Source; what: string; role: Role }[] = []
  for (const s of current?.sources ?? []) {
    if (s.provider !== slug) continue
    const what = s.classification === 'observed' ? 'Current conditions (measured)' : 'Current conditions (modeled)'
    out.push({ source: s, what, role: s.used ? { label: s.note ? 'Fills in' : 'Answers', tone: 'success', note: s.note } : { label: 'Standby', tone: 'neutral', note: s.note } })
  }
  for (const s of forecast?.considered ?? []) {
    if (s.provider !== slug) continue
    const answering = forecast?.source.provider === slug
    out.push({
      source: s,
      what: 'Forecast',
      role: answering
        ? forecast?.fallback
          ? { label: 'Answers as fallback', tone: 'warning', note: 'The preferred forecast is not available' }
          : { label: 'Answers', tone: 'success' }
        : s.used
          ? { label: 'Fills in', tone: 'accent', note: s.note }
          : { label: 'Not used', tone: 'neutral', note: s.note },
    })
  }
  return out
}

/**
 * Inspection shows, per provider, what it collects for the location: when
 * each job last ran and succeeded, the newest data, the next run, failures,
 * and which answers it gives now. Managers can collect at once.
 */
export function Inspection({
  location,
  providers,
  types,
  jobs,
  current,
  forecast,
  canManage,
}: {
  location: Location
  providers: Provider[]
  types: ProviderType[]
  jobs: Job[]
  current: Current | undefined
  forecast: Forecast | undefined
  canManage: boolean
}) {
  const collect = useAppMutation({
    mutationFn: (provider: string) => api.post('/jobs/run', { body: { location: location.id, provider } }),
    invalidate: [['jobs']],
    success: (r) => (r.jobs ? `Collecting now: ${r.jobs} ${r.jobs === 1 ? 'job' : 'jobs'} started.` : 'Nothing to collect from this provider here.'),
  })
  const shown = providers.filter((p) => jobs.some((j) => j.provider_id === p.id) || rolesOf(p.slug, current, forecast).length > 0)
  if (shown.length === 0) return <p className="text-meta font-normal text-muted">No provider collects for this location yet.</p>

  return (
    <div className="grid gap-3 lg:grid-cols-2">
      {shown.map((p) => {
        const type = types.find((t) => t.type === p.type)
        const own = jobs.filter((j) => j.provider_id === p.id)
        const roles = rolesOf(p.slug, current, forecast)
        const station = roles.find((r) => r.source.station_name || r.source.station)?.source
        const attribution = roles[0]?.source.attribution || type?.attribution
        const model = forecast?.source.provider === p.slug ? forecast.model : p.config?.model
        return (
          <section key={p.id} aria-label={p.name} className="flex flex-col gap-3 rounded-lg border border-subtle bg-surface p-3">
            <header className="flex flex-wrap items-center gap-2">
              <h4 className="text-[13px] font-semibold text-primary">{p.name}</h4>
              <HealthBadge health={p.health} />
              <span className="flex-1" />
              {canManage && location.collect && (
                <Button size="sm" disabled={collect.isPending && collect.variables === p.slug} onClick={() => collect.mutate(p.slug)}>
                  <RefreshCw className={cn(collect.isPending && collect.variables === p.slug && 'animate-spin')} />
                  Collect now
                </Button>
              )}
            </header>
            {roles.length > 0 && (
              <ul className="flex flex-col gap-1 text-meta font-normal" aria-label="Used for">
                {roles.map((r, i) => (
                  <li key={i} className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
                    <span className="text-secondary">{r.what}</span>
                    <Badge tone={r.role.tone}>{r.role.label}</Badge>
                    <FreshnessBadge freshness={r.source.freshness} quiet />
                    {r.role.note && <span className="text-muted">{r.role.note}</span>}
                  </li>
                ))}
              </ul>
            )}
            {(station || model) && (
              <p className="text-meta font-normal text-muted">
                {station && (
                  <>
                    Station <span className="text-secondary">{station.station_name || station.station}</span>
                    {station.distance_m !== undefined && <> ({formatDistance(station.distance_m)})</>}
                  </>
                )}
                {station && model && ' · '}
                {model && (
                  <>
                    Model <span className="font-mono text-secondary">{model}</span>
                  </>
                )}
              </p>
            )}
            {own.length > 0 && (
              // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- a scrolling region has to be reachable by keyboard
              <div role="region" aria-label={`${p.name} collection`} tabIndex={0} className="relative overflow-x-auto outline-none focus-visible:ring-[3px] focus-visible:ring-accent/25">
                <table className="w-full border-separate border-spacing-0 text-meta" aria-label={`${p.name} collection`}>
                  <thead>
                    <tr className="text-micro text-muted">
                      <th scope="col" className="border-b border-subtle py-1 pr-2 text-left">
                        Collects
                      </th>
                      <th scope="col" className="border-b border-subtle px-2 py-1 text-left">
                        Last run
                      </th>
                      <th scope="col" className="border-b border-subtle px-2 py-1 text-left">
                        Newest data
                      </th>
                      <th scope="col" className="border-b border-subtle px-2 py-1 text-left">
                        Next
                      </th>
                    </tr>
                  </thead>
                  <tbody>
                    {own.map((j) => (
                      <tr key={j.id} className="group align-top">
                        <th scope="row" className="border-b border-subtle py-1 pr-2 text-left font-normal text-secondary group-last:border-b-0">
                          {capabilityLabel(j.capability)}
                          <span className="block text-micro text-muted">every {formatDuration(j.interval_seconds * 1000)}</span>
                          {!j.location_id && <span className="block text-micro text-muted">{j.scope.startsWith('country:') ? `all of ${j.scope.slice(8)}` : 'shared'}</span>}
                        </th>
                        <td className="border-b border-subtle px-2 py-1 group-last:border-b-0">
                          <span className="flex items-center gap-1.5">
                            <span
                              aria-hidden="true"
                              className={cn('size-1.5 rounded-full', j.consecutive_failures > 0 ? 'bg-danger' : j.last_outcome === 'ok' ? 'bg-success' : 'bg-muted')}
                            />
                            <RelativeTime value={j.last_run_at} className="text-secondary" />
                          </span>
                          {j.consecutive_failures > 0 && (
                            <span className="block text-micro text-danger-fg">
                              {j.consecutive_failures} {j.consecutive_failures === 1 ? 'failure' : 'failures'} · last success <RelativeTime value={j.last_success_at} />
                            </span>
                          )}
                          {j.consecutive_failures > 0 && j.last_error && <span className="block max-w-72 text-micro break-words text-danger-fg">{j.last_error}</span>}
                          {!j.last_run_at && <span className="text-muted">not yet</span>}
                        </td>
                        <td className="border-b border-subtle px-2 py-1 text-secondary group-last:border-b-0">
                          <RelativeTime value={j.last_data_at} />
                        </td>
                        <td className="border-b border-subtle px-2 py-1 text-muted group-last:border-b-0">
                          <RelativeTime value={j.next_run_at} />
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
            {attribution && <p className="mt-auto border-t border-subtle pt-2 text-micro font-normal text-muted">{attribution}</p>}
          </section>
        )
      })}
    </div>
  )
}
