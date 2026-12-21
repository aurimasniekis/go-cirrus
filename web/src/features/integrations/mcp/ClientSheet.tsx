import * as React from 'react'
import { KeyRound, Pencil, Trash2 } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Dialog, DialogContent, DialogFooter } from '@/components/ui/dialog'
import { Field } from '@/components/ui/field'
import { Input, NativeSelect } from '@/components/ui/input'
import { KVList } from '@/components/ui/kv-list'
import { Notice } from '@/components/ui/notice'
import { Sheet, SheetContent } from '@/components/ui/sheet'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { api, errorMessage } from '@/lib/api/client'
import type { McpClient, McpToken } from '@/lib/api/types'
import { formatCount } from '@/lib/format'
import { useAppMutation } from '@/lib/mutation'
import { useCan } from '@/lib/session'
import { useFreshToken } from '../fresh-token'
import { coordinatesLabel, isSet } from '../helpers'
import { EnabledBadge, Stamp, When } from '../parts'
import { RequestsTable } from './RequestsTable'
import { TokenDialog } from './TokenDialog'

export const SHEET_TABS = ['details', 'tokens', 'requests'] as const
export type SheetTab = (typeof SHEET_TABS)[number]

interface Props {
  client: McpClient
  tab: SheetTab
  onTab: (t: SheetTab) => void
  onClose: () => void
  onEdit: (c: McpClient) => void
  onDelete: (c: McpClient) => void
}

/** ClientSheet shows one MCP client: what it may ask, its tokens and what it asked lately. */
export function ClientSheet({ client, tab, onTab, onClose, onEdit, onDelete }: Props) {
  const manage = useCan('clients:manage')
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent
        width={600}
        title={client.name}
        description={<span className="font-mono text-[12.5px]">{client.slug}</span>}
        actions={
          manage && (
            <Button size="sm" onClick={() => onEdit(client)}>
              <Pencil aria-hidden="true" /> Edit
            </Button>
          )
        }
      >
        <Tabs value={tab} onValueChange={(t) => onTab(t as SheetTab)}>
          <TabsList>
            <TabsTrigger value="details">Details</TabsTrigger>
            <TabsTrigger value="tokens">
              Tokens <Badge shape="count">{(client.tokens ?? []).length}</Badge>
            </TabsTrigger>
            <TabsTrigger value="requests">Requests</TabsTrigger>
          </TabsList>
          <TabsContent value="details" className="pt-4">
            <Details client={client} manage={manage} onDelete={() => onDelete(client)} />
          </TabsContent>
          <TabsContent value="tokens" className="pt-4">
            <Tokens client={client} manage={manage} />
          </TabsContent>
          <TabsContent value="requests" className="pt-4">
            <RequestsTable client={client.id} compact />
          </TabsContent>
        </Tabs>
      </SheetContent>
    </Sheet>
  )
}

function Details({ client: c, manage, onDelete }: { client: McpClient; manage: boolean; onDelete: () => void }) {
  const tools = c.tools ?? []
  const locations = c.locations ?? []
  const expired = isSet(c.expires_at) && Date.parse(c.expires_at) < Date.now()
  return (
    <div className="flex flex-col gap-6">
      {c.description && <p className="text-[13px] leading-5 whitespace-pre-wrap text-secondary">{c.description}</p>}
      {expired && <Notice tone="warning">The client expired and is refused. Edit it to give it a later date.</Notice>}
      <KVList
        labelWidth="9rem"
        items={[
          { label: 'State', value: <EnabledBadge enabled={c.enabled} /> },
          {
            label: 'Locations',
            value: c.all_locations ? (
              'All saved locations, including later ones'
            ) : locations.length === 0 ? (
              <span className="text-muted">No saved locations</span>
            ) : (
              <span className="flex flex-wrap gap-1">
                {locations.map((l) => (
                  <Badge key={l.location_id} title={l.location}>
                    {l.name}
                  </Badge>
                ))}
              </span>
            ),
          },
          { label: 'Any coordinates', value: c.arbitrary_locations ? 'Yes: temporary locations for the points it asks about' : 'No' },
          { label: 'Coordinates', value: `${coordinatesLabel(c.coordinates)}, or coarser where a location says so` },
          { label: 'History', value: c.history_days > 0 ? `${formatCount(c.history_days)} ${c.history_days === 1 ? 'day' : 'days'} back` : 'None' },
          {
            label: 'Tools',
            value: tools.length ? (
              <span className="flex flex-wrap gap-1">
                {tools.map((t) => (
                  <code key={t} className="rounded-xs bg-surface-hover px-1 font-mono text-micro text-secondary">
                    {t}
                  </code>
                ))}
              </span>
            ) : (
              'All tools'
            ),
          },
          { label: 'Rate limit', value: c.rate_per_minute > 0 ? `${formatCount(c.rate_per_minute)} requests a minute` : 'No limit' },
          { label: 'Stops working', value: <Stamp value={c.expires_at} empty="Never" /> },
          { label: 'Last used', value: <When value={c.last_used_at} /> },
          { label: 'Requests', value: formatCount(c.request_count) },
          { label: 'Added', value: <Stamp value={c.created_at} /> },
          { label: 'ID', value: c.id, mono: true },
        ]}
      />
      {manage && (
        <div className="border-t border-subtle pt-4">
          <Button variant="danger" onClick={onDelete}>
            <Trash2 aria-hidden="true" /> Delete client
          </Button>
        </div>
      )}
    </div>
  )
}

const LIFETIMES = [
  { value: '30', label: '30 days' },
  { value: '90', label: '90 days' },
  { value: '365', label: '1 year' },
  { value: '0', label: 'Never expires' },
]

const expiredAt = (t: McpToken) => isSet(t.expires_at) && Date.parse(t.expires_at) < Date.now()

function Tokens({ client, manage }: { client: McpClient; manage: boolean }) {
  const tokens = client.tokens ?? []
  const { setFresh } = useFreshToken()
  const [name, setName] = React.useState('')
  const [ttl, setTtl] = React.useState('90')
  const [issued, setIssued] = React.useState<{ token: string; expires?: string }>()
  const [revoking, setRevoking] = React.useState<McpToken>()
  const [editing, setEditing] = React.useState<McpToken>()
  const issue = useAppMutation({
    mutationFn: () => api.post('/mcp-clients/{id}/tokens', { path: { id: client.id }, body: { name: name.trim() || 'token', ttl_days: Number(ttl) } }),
    invalidate: [['mcp-clients']],
    forget: true,
    silentErrors: true,
    onSuccess: (r) => {
      setName('')
      setIssued({ token: r.token, expires: r.record.expires_at })
      setFresh({ client: client.name, token: r.token })
    },
  })
  const revoke = useAppMutation({
    mutationFn: (t: McpToken) => api.delete('/mcp-clients/{id}/tokens/{token}', { path: { id: client.id, token: t.id } }),
    invalidate: [['mcp-clients']],
    success: (_, t) => `The token ${t.name} was revoked.`,
  })
  return (
    <div className="flex flex-col gap-5">
      {tokens.length === 0 ? (
        <Notice tone="warning">The client has no tokens, so it cannot connect.{manage && ' Issue one below.'}</Notice>
      ) : (
        <ul aria-label="Tokens" className="divide-y divide-subtle rounded-lg border border-subtle">
          {tokens.map((t) => (
            <li key={t.id} className="flex flex-wrap items-center gap-x-3 gap-y-2 px-3 py-2.5">
              <KeyRound className="size-4 shrink-0 text-muted" aria-hidden="true" />
              <div className="min-w-0 flex-1">
                <p className="flex items-center gap-2 text-[13px] font-medium text-primary">
                  <span className="truncate">{t.name}</span>
                  <span className="font-mono text-micro font-normal text-muted">…{t.hint}</span>
                  {expiredAt(t) && <Badge tone="warning">Expired</Badge>}
                </p>
                <p className="text-meta font-normal text-muted">
                  Issued <Stamp value={t.created_at} className="tabular" /> · {isSet(t.last_used_at) ? <>used <When value={t.last_used_at} /></> : 'never used'} ·{' '}
                  {isSet(t.expires_at) ? (
                    <>
                      {expiredAt(t) ? 'expired' : 'expires'} <Stamp value={t.expires_at} />
                    </>
                  ) : (
                    'does not expire'
                  )}
                </p>
              </div>
              {manage && (
                <div className="flex gap-2">
                  <Button size="sm" onClick={() => setEditing(t)} aria-label={`Edit the token ${t.name}`}>
                    <Pencil aria-hidden="true" /> Edit
                  </Button>
                  <Button size="sm" variant="danger" onClick={() => setRevoking(t)} aria-label={`Revoke the token ${t.name}`}>
                    Revoke
                  </Button>
                </div>
              )}
            </li>
          ))}
        </ul>
      )}
      {manage && (
        <form
          className="flex flex-col gap-3 rounded-lg border border-subtle p-3"
          aria-labelledby="issue-token-title"
          onSubmit={(e) => {
            e.preventDefault()
            issue.mutate()
          }}
        >
          <h3 id="issue-token-title" className="text-section text-primary">
            Issue a token
          </h3>
          {issue.error && <Notice tone="danger">{errorMessage(issue.error)}</Notice>}
          <div className="grid gap-3 sm:grid-cols-[1fr_10rem_auto] sm:items-end">
            <Field label="Name">{(p) => <Input {...p} autoComplete="off" value={name} onChange={(e) => setName(e.target.value)} placeholder="Where it is used, such as laptop" />}</Field>
            <Field label="Expires after">
              {(p) => (
                <NativeSelect {...p} value={ttl} onChange={(e) => setTtl(e.target.value)}>
                  {LIFETIMES.map((l) => (
                    <option key={l.value} value={l.value}>
                      {l.label}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
            <Button type="submit" variant="primary" disabled={issue.isPending}>
              {issue.isPending ? 'Issuing…' : 'Issue token'}
            </Button>
          </div>
        </form>
      )}
      {issued && <TokenDialog client={client.name} token={issued.token} expires={issued.expires} onClose={() => setIssued(undefined)} />}
      {editing && <EditToken client={client} token={editing} onClose={() => setEditing(undefined)} />}
      {revoking && (
        <ConfirmDialog
          open
          onOpenChange={(o) => !o && setRevoking(undefined)}
          tone="danger"
          title={`Revoke the token ${revoking.name}?`}
          description="Whatever uses it is refused from now on. Other tokens of the client keep working."
          confirmLabel="Revoke token"
          onConfirm={() => revoke.mutateAsync(revoking)}
        />
      )}
    </div>
  )
}

/** EditToken renames a token or gives it a new lifetime; the token itself stays the same. */
function EditToken({ client, token, onClose }: { client: McpClient; token: McpToken; onClose: () => void }) {
  const [name, setName] = React.useState(token.name)
  const [ttl, setTtl] = React.useState('keep')
  const save = useAppMutation({
    mutationFn: () =>
      api.patch('/mcp-clients/{id}/tokens/{token}', {
        path: { id: client.id, token: token.id },
        body: { name: name.trim() || 'token', ...(ttl === 'keep' ? {} : { ttl_days: Number(ttl) }) },
      }),
    invalidate: [['mcp-clients']],
    silentErrors: true,
    success: 'The token was saved.',
    onSuccess: onClose,
  })
  const expired = expiredAt(token)
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={`Edit the token ${token.name}`} description={`…${token.hint}. Whatever uses it keeps working; nothing has to be reconfigured.`} size="md">
        <form
          noValidate
          autoComplete="off"
          className="flex flex-col gap-4"
          onSubmit={(e) => {
            e.preventDefault()
            save.mutate()
          }}
        >
          {save.error && <Notice tone="danger">{errorMessage(save.error)}</Notice>}
          <Field label="Name">{(p) => <Input {...p} value={name} onChange={(e) => setName(e.target.value)} />}</Field>
          <Field label="Expires" hint={expired ? 'It has expired; a new lifetime makes it work again.' : 'A new lifetime counts from now.'}>
            {(p) => (
              <NativeSelect {...p} value={ttl} onChange={(e) => setTtl(e.target.value)}>
                <option value="keep">{isSet(token.expires_at) ? `Keep the current date${expired ? ' (expired)' : ''}` : 'Keep: does not expire'}</option>
                {LIFETIMES.map((l) => (
                  <option key={l.value} value={l.value}>
                    {l.value === '0' ? l.label : `${l.label} from now`}
                  </option>
                ))}
              </NativeSelect>
            )}
          </Field>
          <DialogFooter className="mt-2">
            <Button onClick={onClose}>Cancel</Button>
            <Button type="submit" variant="primary" disabled={save.isPending}>
              {save.isPending ? 'Saving…' : 'Save'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
