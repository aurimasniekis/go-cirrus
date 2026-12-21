import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { History } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Dialog, DialogContent } from '@/components/ui/dialog'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { Field } from '@/components/ui/field'
import { Input, NativeSelect } from '@/components/ui/input'
import { Notice } from '@/components/ui/notice'
import { RelativeTime } from '@/components/ui/time'
import { api, ApiError, errorMessage } from '@/lib/api/client'
import { backfillsQuery } from '@/lib/api/queries'
import type { Backfill, Location, Provider, ProviderType } from '@/lib/api/types'
import { useAppMutation } from '@/lib/mutation'
import { cn } from '@/lib/utils'
import { addDays, capabilityLabel, formatLocalDate, localDate } from '@/features/weather/format'
import { usePrefs } from '@/features/weather/hooks'

type HistCap = Backfill['capability']
const HIST: HistCap[] = ['historical_observations', 'historical_modeled']

const STATUS: Record<Backfill['status'], { label: string; tone: 'neutral' | 'accent' | 'success' | 'danger' | 'warning' }> = {
  pending: { label: 'Waiting', tone: 'neutral' },
  running: { label: 'Running', tone: 'accent' },
  done: { label: 'Done', tone: 'success' },
  failed: { label: 'Failed', tone: 'danger' },
  cancelled: { label: 'Cancelled', tone: 'warning' },
}

/**
 * Backfills fetches past days for the location from providers that keep
 * history, and shows the progress of earlier requests. Running ones can be
 * cancelled; days already fetched stay.
 */
export function Backfills({ location, providers, types, canManage }: { location: Location; providers: Provider[]; types: ProviderType[]; canManage: boolean }) {
  const q = useQuery({ ...backfillsQuery(location.id), refetchInterval: (query) => ((query.state.data ?? []).some((b) => b.status === 'pending' || b.status === 'running') ? 3000 : false) })
  const prefs = usePrefs()
  const [starting, setStarting] = React.useState(false)
  const [cancelling, setCancelling] = React.useState<Backfill>()
  const cancel = useAppMutation({
    mutationFn: (id: string) => api.post('/backfills/{id}/cancel', { path: { id } }),
    invalidate: [['backfills'], ['jobs']],
    success: 'Backfill cancelled. Days already fetched are kept.',
  })
  const sources = providers.filter((p) => p.enabled && p.usable && types.find((t) => t.type === p.type)?.capabilities?.some((c) => HIST.includes(c.capability as HistCap)))
  const name = (id: string) => providers.find((p) => p.id === id)?.name ?? id
  const list = [...(q.data ?? [])].sort((a, b) => b.created_at.localeCompare(a.created_at))

  return (
    <div className="flex flex-col gap-3">
      {canManage && (
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className="text-meta font-normal text-muted">Fetch past days from a provider that keeps history. Collected history is used for statistics and forecast accuracy.</p>
          <Button onClick={() => setStarting(true)} disabled={sources.length === 0}>
            <History />
            Backfill history…
          </Button>
        </div>
      )}
      {q.isPending && <Skeleton className="h-24" />}
      {q.isError && <ErrorState title="Backfills could not be loaded" error={q.error} onRetry={() => void q.refetch()} className="py-6" />}
      {q.data && list.length === 0 && <EmptyState icon={History} title="No backfills yet" description="Past days fetched for this location appear here." className="py-8" />}
      {list.length > 0 && (
        <ul className="flex flex-col divide-y divide-subtle rounded-lg border border-subtle bg-surface">
          {list.map((b) => {
            const pct = b.days_total ? Math.round((b.days_done / b.days_total) * 100) : 0
            const active = b.status === 'pending' || b.status === 'running'
            return (
              <li key={b.id} className="flex flex-col gap-1.5 px-3 py-2.5">
                <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                  <span className="text-[13px] font-medium text-primary">{name(b.provider_id)}</span>
                  <span className="text-meta text-muted">{capabilityLabel(b.capability)}</span>
                  <Badge tone={STATUS[b.status].tone}>{STATUS[b.status].label}</Badge>
                  <span className="flex-1" />
                  {canManage && active && (
                    <Button size="sm" variant="ghost" onClick={() => setCancelling(b)}>
                      Cancel
                    </Button>
                  )}
                </div>
                <div className="flex flex-wrap items-center gap-x-3 gap-y-1 text-meta font-normal text-muted">
                  <span className="text-secondary">
                    {formatLocalDate(b.from, prefs)} – {formatLocalDate(b.to, prefs)}
                  </span>
                  <span>
                    {b.days_done} of {b.days_total} days · {b.records.toLocaleString()} records
                  </span>
                  <span>
                    started <RelativeTime value={b.created_at} />
                    {b.created_by && <> by {b.created_by}</>}
                  </span>
                </div>
                <div
                  role="progressbar"
                  aria-label={`${name(b.provider_id)} backfill progress`}
                  aria-valuemin={0}
                  aria-valuemax={100}
                  aria-valuenow={pct}
                  className="h-1.5 overflow-hidden rounded-full bg-surface-hover"
                >
                  <div
                    className={cn('h-full rounded-full', b.status === 'failed' ? 'bg-danger' : b.status === 'cancelled' ? 'bg-warning' : b.status === 'done' ? 'bg-success' : 'bg-accent-solid')}
                    style={{ width: `${pct}%` }}
                  />
                </div>
                {b.error && <p className="text-meta break-words text-danger-fg">{b.error}</p>}
              </li>
            )
          })}
        </ul>
      )}
      {starting && <StartBackfill location={location} sources={sources} types={types} onClose={() => setStarting(false)} />}
      <ConfirmDialog
        open={!!cancelling}
        onOpenChange={(o) => !o && setCancelling(undefined)}
        title="Cancel this backfill?"
        description={cancelling && `${name(cancelling.provider_id)} has fetched ${cancelling.days_done} of ${cancelling.days_total} days. Those stay; the rest are not fetched.`}
        confirmLabel="Cancel backfill"
        cancelLabel="Keep running"
        tone="danger"
        onConfirm={() => cancelling && cancel.mutateAsync(cancelling.id)}
      />
    </div>
  )
}

function StartBackfill({ location, sources, types, onClose }: { location: Location; sources: Provider[]; types: ProviderType[]; onClose: () => void }) {
  const today = localDate(new Date(), location.timezone)
  const [provider, setProvider] = React.useState(sources[0]?.slug ?? '')
  const p = sources.find((s) => s.slug === provider)
  const caps = HIST.filter((c) =>
    types
      .find((t) => t.type === p?.type)
      ?.capabilities?.some((s) => s.capability === c),
  )
  const [capability, setCapability] = React.useState<HistCap>(caps[0] ?? 'historical_observations')
  const cap = caps.includes(capability) ? capability : caps[0]!
  const [from, setFrom] = React.useState(addDays(today, -30))
  const [to, setTo] = React.useState(addDays(today, -1))
  const start = useAppMutation({
    mutationFn: () => api.post('/backfills', { body: { location: location.id, provider, capability: cap, from, to } }),
    invalidate: [['backfills'], ['jobs']],
    success: 'Backfill started.',
    silentErrors: true,
    onSuccess: onClose,
  })
  const fields = start.error instanceof ApiError ? start.error.fieldErrors() : {}
  const spec = types.find((t) => t.type === p?.type)?.capabilities?.find((c) => c.capability === cap)
  const invalid = !from || !to || from > to || to > today

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        title="Backfill history"
        description={`Fetch past days for ${location.name}. Large ranges take a while; progress shows here.`}
        footer={
          <>
            <Button variant="ghost" onClick={onClose}>
              Cancel
            </Button>
            <Button variant="primary" disabled={invalid || !provider || start.isPending} onClick={() => start.mutate()}>
              {start.isPending ? 'Starting…' : 'Start backfill'}
            </Button>
          </>
        }
      >
        <form
          className="flex flex-col gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (!invalid) start.mutate()
          }}
        >
          <Field label="Provider" error={fields.provider}>
            {(f) => (
              <NativeSelect {...f} value={provider} onChange={(e) => setProvider(e.target.value)}>
                {sources.map((s) => (
                  <option key={s.slug} value={s.slug}>
                    {s.name}
                  </option>
                ))}
              </NativeSelect>
            )}
          </Field>
          <Field label="Data" error={fields.capability} hint={spec?.notes}>
            {(f) => (
              <NativeSelect {...f} value={cap} onChange={(e) => setCapability(e.target.value as HistCap)}>
                {caps.map((c) => (
                  <option key={c} value={c}>
                    {c === 'historical_observations' ? 'Measurements (observed)' : 'Model reanalysis (modeled, not measured)'}
                  </option>
                ))}
              </NativeSelect>
            )}
          </Field>
          <div className="grid grid-cols-2 gap-3">
            <Field label="From" error={fields.from}>
              {(f) => <Input {...f} type="date" value={from} max={to || today} onChange={(e) => setFrom(e.target.value)} />}
            </Field>
            <Field label="To" error={fields.to ?? (to > today ? 'Cannot be in the future' : undefined)}>
              {(f) => <Input {...f} type="date" value={to} min={from} max={today} onChange={(e) => setTo(e.target.value)} />}
            </Field>
          </div>
          <p className="text-meta font-normal text-muted">Local dates in {location.timezone}.</p>
          {start.isError && !Object.keys(fields).length && <Notice tone="danger">{errorMessage(start.error)}</Notice>}
          <button type="submit" hidden />
        </form>
      </DialogContent>
    </Dialog>
  )
}
