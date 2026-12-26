import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { Bot, Ellipsis, KeyRound, Pencil, Plus, Trash2 } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button, IconButton } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { DataTable, type Column } from '@/components/ui/data-table'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { EmptyState, ErrorState } from '@/components/ui/feedback'
import { announce } from '@/lib/announce'
import { api, errorMessage, type Versioned } from '@/lib/api/client'
import { mcpClientsQuery } from '@/lib/api/queries'
import type { McpClient } from '@/lib/api/types'
import { formatCount } from '@/lib/format'
import { useAppMutation } from '@/lib/mutation'
import { useCan } from '@/lib/session'
import { useFreshToken } from '../fresh-token'
import { coordinatesLabel, isSet, locationScope } from '../helpers'
import { EnabledBadge, PanelHeading, Stamp, When } from '../parts'
import { ClientDialog } from './ClientDialog'
import { ClientSheet, type SheetTab } from './ClientSheet'
import { TokenDialog } from './TokenDialog'

type Open = { kind: 'create' } | { kind: 'edit'; client: Versioned<McpClient> } | { kind: 'token'; client: McpClient; token: string } | { kind: 'delete'; client: McpClient }

export interface Selection {
  client?: string
  tab?: SheetTab
}

/** McpClientsPanel lists the MCP clients; `selected` is the client whose sheet is open. */
export function McpClientsPanel({ selected, onSelect }: { selected: Selection; onSelect: (s: Selection) => void }) {
  const q = useQuery(mcpClientsQuery)
  const manage = useCan('clients:manage')
  const { setFresh } = useFreshToken()
  const [open, setOpen] = React.useState<Open>()
  const close = () => setOpen(undefined)

  const remove = useAppMutation({
    mutationFn: (c: McpClient) => api.delete('/mcp-clients/{id}', { path: { id: c.id } }),
    invalidate: [['mcp-clients']],
    success: (_, c) => `${c.name} was deleted. Its tokens no longer work.`,
    onSuccess: (_, c) => c.id === selected.client && onSelect({}),
  })

  /** Loads the current version first: a change names the version it is based on. */
  const edit = async (c: McpClient) => {
    try {
      setOpen({ kind: 'edit', client: await api.getVersioned('/mcp-clients/{id}', { path: { id: c.id } }) })
    } catch (e) {
      announce(errorMessage(e), 'error')
    }
  }
  const show = (c: McpClient, tab?: SheetTab) => onSelect({ client: c.id, tab })

  const columns: Column<McpClient>[] = [
    {
      id: 'name',
      header: 'Client',
      grow: true,
      cell: (c) => (
        <div className="min-w-0 py-1">
          <button type="button" onClick={() => show(c)} className="block max-w-full truncate text-left text-[13px] font-medium text-mcp-fg hover:underline">
            {c.name}
          </button>
          <span className="block truncate text-micro font-normal text-muted">{c.description || c.slug}</span>
        </div>
      ),
    },
    {
      id: 'locations',
      header: 'Locations',
      width: '10rem',
      from: 'md',
      cell: (c) => (
        <span className="block truncate" title={(c.locations ?? []).map((l) => l.name).join(', ')}>
          {locationScope(c)}
        </span>
      ),
    },
    {
      id: 'access',
      header: 'Coordinates · history',
      width: '11rem',
      from: 'xl',
      cell: (c) => (
        <span className="text-secondary">
          {coordinatesLabel(c.coordinates)} · <span className="tabular">{c.history_days > 0 ? `${formatCount(c.history_days)} d` : 'none'}</span>
        </span>
      ),
    },
    {
      id: 'tools',
      header: 'Tools',
      width: '6rem',
      from: 'lg',
      cell: (c) => ((c.tools ?? []).length ? <span className="tabular">{(c.tools ?? []).length} chosen</span> : <span className="text-muted">All</span>),
    },
    {
      id: 'rate',
      header: 'Rate',
      width: '5.5rem',
      align: 'right',
      from: 'xl',
      cell: (c) => <span className="tabular">{c.rate_per_minute > 0 ? `${formatCount(c.rate_per_minute)}/min` : 'No limit'}</span>,
    },
    { id: 'used', header: 'Last used', width: '7.5rem', from: 'sm', cell: (c) => <When value={c.last_used_at} /> },
    { id: 'requests', header: 'Requests', width: '6rem', align: 'right', from: 'lg', cell: (c) => <span className="tabular">{formatCount(c.request_count)}</span> },
    {
      id: 'expires',
      header: 'Expires',
      width: '8.5rem',
      from: 'xl',
      cell: (c) =>
        isSet(c.expires_at) && Date.parse(c.expires_at) < Date.now() ? <Badge tone="warning">Expired</Badge> : <Stamp value={c.expires_at} empty="Never" className="tabular text-secondary" />,
    },
    { id: 'state', header: 'State', width: '6rem', cell: (c) => <EnabledBadge enabled={c.enabled} /> },
    {
      id: 'actions',
      header: '',
      width: '3rem',
      align: 'right',
      cell: (c) =>
        manage && (
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <IconButton label={`Actions for ${c.name}`} icon={<Ellipsis />} size="icon-sm" tooltip={false} />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={() => void edit(c)}>
                <Pencil aria-hidden="true" /> Edit
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => show(c, 'tokens')}>
                <KeyRound aria-hidden="true" /> Tokens
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem destructive onSelect={() => setOpen({ kind: 'delete', client: c })}>
                <Trash2 aria-hidden="true" /> Delete
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        ),
    },
  ]

  const current = q.data?.find((c) => c.id === selected.client)

  return (
    <section aria-labelledby="mcp-clients" className="flex flex-col gap-4">
      <PanelHeading
        id="mcp-clients"
        title="Clients"
        description="Each assistant gets its own tokens, locations and limits. A location a client may not see answers as if it did not exist."
        actions={
          manage && (
            <Button variant="primary" onClick={() => setOpen({ kind: 'create' })}>
              <Plus aria-hidden="true" /> New client
            </Button>
          )
        }
      />
      {q.isError ? (
        <ErrorState title="The MCP clients could not be loaded" error={q.error} onRetry={() => void q.refetch()} />
      ) : (
        <DataTable
          label="MCP clients"
          columns={columns}
          rows={q.data}
          rowId={(c) => c.id}
          rowHeight={48}
          selectedId={selected.client}
          onRowClick={(c) => show(c)}
          empty={
            <EmptyState
              icon={Bot}
              tone="accent"
              title="No MCP clients yet"
              description="Add one for each assistant, such as Claude or Foreman, that should answer questions about the weather."
              action={
                manage && (
                  <Button onClick={() => setOpen({ kind: 'create' })}>
                    <Plus aria-hidden="true" /> New client
                  </Button>
                )
              }
            />
          }
        />
      )}

      {current && (
        <ClientSheet
          client={current}
          tab={selected.tab ?? 'details'}
          onTab={(tab) => onSelect({ client: current.id, tab: tab === 'details' ? undefined : tab })}
          onClose={() => onSelect({})}
          onEdit={(c) => void edit(c)}
          onDelete={(c) => setOpen({ kind: 'delete', client: c })}
        />
      )}
      {(open?.kind === 'create' || open?.kind === 'edit') && (
        <ClientDialog
          client={open.kind === 'edit' ? open.client : undefined}
          onClose={close}
          onCreated={(client, token) => {
            setFresh({ client: client.name, token })
            setOpen({ kind: 'token', client, token })
          }}
        />
      )}
      {open?.kind === 'token' && (
        <TokenDialog
          client={open.client.name}
          token={open.token}
          expires={open.client.tokens?.[0]?.expires_at}
          onClose={() => {
            onSelect({ client: open.client.id })
            close()
          }}
        />
      )}
      {open?.kind === 'delete' && (
        <ConfirmDialog
          open
          onOpenChange={(o) => !o && close()}
          tone="danger"
          title={`Delete ${open.client.name}?`}
          description="Its tokens stop working at once. This cannot be undone."
          confirmLabel="Delete client"
          onConfirm={() => remove.mutateAsync(open.client)}
        />
      )}
    </section>
  )
}
