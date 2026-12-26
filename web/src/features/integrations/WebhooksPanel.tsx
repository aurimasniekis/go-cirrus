import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { ChevronRight, Ellipsis, KeyRound, Pencil, Plus, Send, Trash2, Webhook as WebhookIcon } from 'lucide-react'
import { Button, IconButton } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { DataTable, type Column } from '@/components/ui/data-table'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { EmptyState, ErrorState } from '@/components/ui/feedback'
import { useLocations } from '@/features/weather/hooks'
import { announce } from '@/lib/announce'
import { api, errorMessage, type Versioned } from '@/lib/api/client'
import { webhooksQuery } from '@/lib/api/queries'
import type { Webhook } from '@/lib/api/types'
import { useAppMutation } from '@/lib/mutation'
import { useCan } from '@/lib/session'
import { DeliveryFormat } from './DeliveryFormat'
import { DeliveryStatus, EnabledBadge, PanelHeading, When } from './parts'
import { SecretDialog } from './SecretDialog'
import { WebhookDialog } from './WebhookDialog'
import { WebhookSheet } from './WebhookSheet'

type Open =
  | { kind: 'create' }
  | { kind: 'edit'; webhook: Versioned<Webhook> }
  | { kind: 'secret'; name: string; secret: string; rotated?: boolean }
  | { kind: 'rotate' | 'delete'; webhook: Webhook }

/** WebhooksPanel lists the webhooks; `selected` is the one whose sheet is open. */
export function WebhooksPanel({ selected, onSelect }: { selected?: string; onSelect: (id: string | undefined) => void }) {
  const q = useQuery(webhooksQuery)
  const manage = useCan('publishing:manage')
  const locations = useLocations()
  const names = new Map((locations.data ?? []).map((l) => [l.slug, l.name]))
  const [open, setOpen] = React.useState<Open>()
  const close = () => setOpen(undefined)
  /** Closes a confirmation, but not the secret its action may have opened meanwhile. */
  const closeConfirm = () => setOpen((o) => (o?.kind === 'rotate' || o?.kind === 'delete' ? undefined : o))

  const test = useAppMutation({
    mutationFn: (w: Webhook) => api.post('/webhooks/{id}/test', { path: { id: w.id } }),
    invalidate: [['webhook']],
    onSuccess: (d, w) => {
      if (d.status === 'succeeded') announce(`${w.name} answered${d.response_status ? ` with HTTP ${d.response_status}` : ''}.`, 'success')
      else announce(`The test to ${w.name} failed${d.last_error ? `: ${d.last_error}` : d.response_status ? ` with HTTP ${d.response_status}` : ''}.`, 'error')
    },
  })
  const rotate = useAppMutation({
    mutationFn: (w: Webhook) => api.post('/webhooks/{id}/rotate-secret', { path: { id: w.id } }),
    invalidate: [['webhook']],
    forget: true,
    onSuccess: (r, w) => setOpen({ kind: 'secret', name: w.name, secret: r.secret, rotated: true }),
  })
  const remove = useAppMutation({
    mutationFn: (w: Webhook) => api.delete('/webhooks/{id}', { path: { id: w.id } }),
    invalidate: [['webhook']],
    success: (_, w) => `${w.name} was deleted.`,
    onSuccess: (_, w) => w.id === selected && onSelect(undefined),
  })

  /** Loads the current version first: a change names the version it is based on. */
  const edit = async (w: Webhook) => {
    try {
      setOpen({ kind: 'edit', webhook: await api.getVersioned('/webhooks/{id}', { path: { id: w.id } }) })
    } catch (e) {
      announce(errorMessage(e), 'error')
    }
  }

  const columns: Column<Webhook>[] = [
    {
      id: 'name',
      header: 'Webhook',
      grow: true,
      cell: (w) => (
        <div className="min-w-0 py-1">
          <button type="button" onClick={() => onSelect(w.id)} className="block max-w-full truncate text-left text-[13px] font-medium text-primary hover:underline">
            {w.name}
          </button>
          <span className="block truncate font-mono text-micro font-normal text-muted">{w.url}</span>
        </div>
      ),
    },
    {
      id: 'events',
      header: 'Events',
      width: '13rem',
      from: 'md',
      cell: (w) => ((w.event_types ?? []).length ? <span className="block truncate font-mono text-[12px]">{(w.event_types ?? []).join(', ')}</span> : <span className="text-muted">All</span>),
    },
    {
      id: 'locations',
      header: 'Locations',
      width: '10rem',
      from: 'lg',
      cell: (w) => {
        const l = w.locations ?? []
        return l.length ? <span className="block truncate">{l.map((s) => names.get(s) ?? s).join(', ')}</span> : <span className="text-muted">All</span>
      },
    },
    {
      id: 'last',
      header: 'Last delivery',
      width: '11rem',
      from: 'sm',
      cell: (w) =>
        w.last_status ? (
          <span className="flex items-center gap-2">
            <DeliveryStatus status={w.last_status} />
            <When value={w.last_delivery_at} className="text-meta font-normal text-muted" />
          </span>
        ) : (
          <span className="text-muted">Never</span>
        ),
    },
    { id: 'enabled', header: 'State', width: '6rem', cell: (w) => <EnabledBadge enabled={w.enabled} /> },
    {
      id: 'actions',
      header: '',
      width: '3rem',
      align: 'right',
      cell: (w) =>
        manage && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <IconButton label={`Actions for ${w.name}`} icon={<Ellipsis />} size="icon-sm" tooltip={false} />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={() => void edit(w)}>
                <Pencil aria-hidden="true" /> Edit
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => test.mutate(w)}>
                <Send aria-hidden="true" /> Send test
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => setOpen({ kind: 'rotate', webhook: w })}>
                <KeyRound aria-hidden="true" /> New signing secret
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem destructive onSelect={() => setOpen({ kind: 'delete', webhook: w })}>
                <Trash2 aria-hidden="true" /> Delete
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        ),
    },
  ]

  const current = q.data?.find((w) => w.id === selected)

  return (
    <div className="flex flex-col gap-8">
      <section aria-labelledby="webhooks-title" className="flex flex-col gap-4">
        <PanelHeading
          id="webhooks-title"
          title="Webhooks"
          description="Signed HTTP POSTs of published events, retried with backoff until the receiver answers with a 2xx. Each webhook has its own event and location filters."
          actions={
            manage && (
              <Button variant="primary" onClick={() => setOpen({ kind: 'create' })}>
                <Plus aria-hidden="true" /> New webhook
              </Button>
            )
          }
        />
        {q.isError ? (
          <ErrorState title="The webhooks could not be loaded" error={q.error} onRetry={() => void q.refetch()} />
        ) : (
          <DataTable
            label="Webhooks"
            columns={columns}
            rows={q.data}
            rowId={(w) => w.id}
            rowHeight={48}
            selectedId={selected}
            onRowClick={(w) => onSelect(w.id)}
            empty={
              <EmptyState
                icon={WebhookIcon}
                title="No webhooks yet"
                description="A webhook sends weather, warning, rule and provider events to another service, such as Home Assistant or n8n."
                action={
                  manage && (
                    <Button onClick={() => setOpen({ kind: 'create' })}>
                      <Plus aria-hidden="true" /> New webhook
                    </Button>
                  )
                }
              />
            }
          />
        )}
      </section>

      <details className="group rounded-lg border border-subtle bg-surface">
        <summary className="flex cursor-pointer list-none items-center gap-2 rounded-lg px-4 py-3 text-section text-primary focus-visible:ring-[3px] focus-visible:ring-accent/25 focus-visible:outline-none [&::-webkit-details-marker]:hidden">
          <ChevronRight aria-hidden="true" className="size-4 text-muted transition-transform duration-150 group-open:rotate-90" />
          Receiving deliveries
          <span className="text-meta font-normal text-muted">Headers, signature and an example body</span>
        </summary>
        <div className="border-t border-subtle p-4">
          <DeliveryFormat />
        </div>
      </details>

      {current && (
        <WebhookSheet
          webhook={current}
          onClose={() => onSelect(undefined)}
          onTest={(w) => test.mutate(w)}
          testing={test.isPending}
          onEdit={(w) => void edit(w)}
          onRotate={(w) => setOpen({ kind: 'rotate', webhook: w })}
          onDelete={(w) => setOpen({ kind: 'delete', webhook: w })}
        />
      )}
      {(open?.kind === 'create' || open?.kind === 'edit') && (
        <WebhookDialog webhook={open.kind === 'edit' ? open.webhook : undefined} onClose={close} onCreated={(w, secret) => setOpen({ kind: 'secret', name: w.name, secret })} />
      )}
      {open?.kind === 'secret' && <SecretDialog name={open.name} secret={open.secret} rotated={open.rotated} onClose={close} />}
      {open?.kind === 'rotate' && (
        <ConfirmDialog
          open
          onOpenChange={(o) => !o && closeConfirm()}
          title={`New signing secret for ${open.webhook.name}?`}
          description="The old secret stops working at once. The receiver has to be given the new one, or it will refuse deliveries."
          confirmLabel="Replace secret"
          onConfirm={() => rotate.mutateAsync(open.webhook)}
        />
      )}
      {open?.kind === 'delete' && (
        <ConfirmDialog
          open
          onOpenChange={(o) => !o && closeConfirm()}
          tone="danger"
          title={`Delete ${open.webhook.name}?`}
          description="Waiting deliveries are dropped, and the delivery history goes with it."
          confirmLabel="Delete webhook"
          onConfirm={() => remove.mutateAsync(open.webhook)}
        />
      )}
    </div>
  )
}
