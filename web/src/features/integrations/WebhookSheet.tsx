import { useQuery } from '@tanstack/react-query'
import { Inbox, KeyRound, Pencil, RotateCcw, Send, Trash2 } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { KVList } from '@/components/ui/kv-list'
import { Sheet, SheetContent } from '@/components/ui/sheet'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { useLocations } from '@/features/weather/hooks'
import { api } from '@/lib/api/client'
import type { Delivery, Webhook } from '@/lib/api/types'
import { formatDuration } from '@/lib/format'
import { useAppMutation } from '@/lib/mutation'
import { useCan } from '@/lib/session'
import { DeliveryFormat } from './DeliveryFormat'
import { isSet } from './helpers'
import { DeliveryStatus, EnabledBadge, Stamp, When } from './parts'
import { webhookDeliveriesQuery } from './queries'

interface Props {
  webhook: Webhook
  onClose: () => void
  onTest: (w: Webhook) => void
  onEdit: (w: Webhook) => void
  onRotate: (w: Webhook) => void
  onDelete: (w: Webhook) => void
  testing?: boolean
}

/** WebhookSheet shows a webhook, its recent deliveries (which can be sent again) and what a delivery looks like. */
export function WebhookSheet({ webhook: w, onClose, onTest, onEdit, onRotate, onDelete, testing }: Props) {
  const manage = useCan('publishing:manage')
  const locations = useLocations()
  const names = new Map((locations.data ?? []).map((l) => [l.slug, l.name]))
  const types = w.event_types ?? []
  const locs = w.locations ?? []
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent
        width={600}
        title={w.name}
        description={<span className="font-mono text-[12.5px] break-all">{w.url}</span>}
        actions={
          manage && (
            <Button size="sm" onClick={() => onTest(w)} disabled={testing}>
              <Send aria-hidden="true" /> {testing ? 'Sending…' : 'Send test'}
            </Button>
          )
        }
      >
        <Tabs defaultValue="deliveries">
          <TabsList>
            <TabsTrigger value="deliveries">Deliveries</TabsTrigger>
            <TabsTrigger value="details">Details</TabsTrigger>
            <TabsTrigger value="format">Payload</TabsTrigger>
          </TabsList>
          <TabsContent value="deliveries" className="pt-4">
            <Deliveries webhook={w} manage={manage} />
          </TabsContent>
          <TabsContent value="details" className="pt-4">
            <div className="flex flex-col gap-6">
              <KVList
                labelWidth="8rem"
                items={[
                  { label: 'State', value: <EnabledBadge enabled={w.enabled} /> },
                  {
                    label: 'Events',
                    value: types.length ? (
                      <span className="flex flex-wrap gap-1">
                        {types.map((t) => (
                          <code key={t} className="rounded-xs bg-surface-hover px-1 font-mono text-micro text-secondary">
                            {t}
                          </code>
                        ))}
                      </span>
                    ) : (
                      'Every event'
                    ),
                  },
                  {
                    label: 'Locations',
                    value: locs.length ? (
                      <span className="flex flex-wrap gap-1">
                        {locs.map((l) => (
                          <Badge key={l} title={l}>
                            {names.get(l) ?? l}
                          </Badge>
                        ))}
                      </span>
                    ) : (
                      'Every location, and provider events'
                    ),
                  },
                  { label: 'Timeout', value: `${w.timeout_s} s` },
                  { label: 'Attempts', value: `Up to ${w.max_attempts}` },
                  { label: 'Secret', value: w.secret_hint ? `…${w.secret_hint}` : '—', mono: true },
                  { label: 'Last delivery', value: w.last_status ? <span className="flex items-center gap-2"><DeliveryStatus status={w.last_status} /> <When value={w.last_delivery_at} /></span> : 'Never' },
                  { label: 'Created', value: <Stamp value={w.created_at} /> },
                  { label: 'ID', value: w.id, mono: true },
                ]}
              />
              {manage && (
                <div className="flex flex-wrap gap-2 border-t border-subtle pt-4">
                  <Button onClick={() => onEdit(w)}>
                    <Pencil aria-hidden="true" /> Edit
                  </Button>
                  <Button onClick={() => onRotate(w)}>
                    <KeyRound aria-hidden="true" /> New signing secret
                  </Button>
                  <Button variant="danger" onClick={() => onDelete(w)}>
                    <Trash2 aria-hidden="true" /> Delete
                  </Button>
                </div>
              )}
            </div>
          </TabsContent>
          <TabsContent value="format" className="pt-4">
            <DeliveryFormat />
          </TabsContent>
        </Tabs>
      </SheetContent>
    </Sheet>
  )
}

function Deliveries({ webhook, manage }: { webhook: Webhook; manage: boolean }) {
  const deliveries = useQuery(webhookDeliveriesQuery(webhook.id))
  if (deliveries.isPending) return <Skeleton className="h-32" />
  if (deliveries.isError) return <ErrorState title="The deliveries could not be loaded" error={deliveries.error} onRetry={() => void deliveries.refetch()} className="py-6" />
  if (deliveries.data.length === 0) return <EmptyState icon={Inbox} title="Nothing delivered yet" description="Deliveries appear here when a matching event is published, or after a test." className="py-8" />
  return (
    <ul aria-label="Deliveries" className="divide-y divide-subtle overflow-hidden rounded-lg border border-subtle bg-canvas">
      {deliveries.data.map((d) => (
        <DeliveryRow key={d.id} delivery={d} manage={manage} />
      ))}
    </ul>
  )
}

function DeliveryRow({ delivery: d, manage }: { delivery: Delivery; manage: boolean }) {
  const redeliver = useAppMutation({
    mutationFn: () => api.post('/webhook-deliveries/{id}/redeliver', { path: { id: d.id } }),
    invalidate: [['webhook']],
    success: 'The delivery was queued again.',
  })
  return (
    <li className="flex flex-col gap-1 px-3 py-2.5">
      <div className="flex items-center gap-2">
        <DeliveryStatus status={d.status} />
        <span className="min-w-0 flex-1 truncate font-mono text-[12.5px] text-primary">{d.event_type}</span>
        {manage && (d.status === 'dead' || d.status === 'failed') && (
          <Button size="sm" disabled={redeliver.isPending} onClick={() => redeliver.mutate()} aria-label={`Deliver ${d.event_type} again`}>
            <RotateCcw aria-hidden="true" /> Redeliver
          </Button>
        )}
      </div>
      <p className="flex flex-wrap gap-x-3 text-meta font-normal text-muted">
        <Stamp value={isSet(d.delivered_at) ? d.delivered_at : d.created_at} />
        {d.response_status > 0 ? <span className="tabular">HTTP {d.response_status}</span> : d.attempts > 0 && <span>No HTTP answer</span>}
        <span className="tabular">
          {d.attempts} {d.attempts === 1 ? 'attempt' : 'attempts'}
        </span>
        {d.duration_ms > 0 && <span className="tabular">{formatDuration(d.duration_ms)}</span>}
        {d.status === 'failed' && isSet(d.next_attempt_at) && (
          <span>
            next <When value={d.next_attempt_at} />
          </span>
        )}
      </p>
      {d.last_error && <p className="text-meta font-normal break-words text-danger-fg">{d.last_error}</p>}
    </li>
  )
}
