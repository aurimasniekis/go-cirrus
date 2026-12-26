import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { AlertTriangle, MapPin, MoreHorizontal, Plus, RefreshCw, RotateCcw, Search, Trash2, ExternalLink, Copy } from 'lucide-react'
import { PageContainer, PageHeader } from '@/components/shell/PageHeader'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Dialog, DialogContent, DialogFooter } from '@/components/ui/dialog'
import { DataTable, type Column, type Sort } from '@/components/ui/data-table'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { EmptyState, ErrorState } from '@/components/ui/feedback'
import { Input } from '@/components/ui/input'
import { RelativeTime } from '@/components/ui/time'
import { Segmented } from '@/components/ui/segmented'
import { Tooltip } from '@/components/ui/tooltip'
import { currentQuery, locationsQuery } from '@/lib/api/queries'
import type { Location } from '@/lib/api/types'
import { useCan } from '@/lib/session'
import { ConditionIcon, conditionLabel, currentIsDay } from '@/features/weather/conditions'
import { formatValue, MISSING } from '@/features/weather/format'
import { useLocations } from '@/features/weather/hooks'
import { useProviders } from '@/features/weather/providers'
import { AddLocationDialog } from './AddLocationDialog'
import { useCollectNow, useLocationStatus, useRemoveLocation, useRestoreLocation, type LocationStatus } from './model'

export interface LocationsSearch {
  q?: string
  sort?: string
  removed?: boolean
  add?: boolean
}

/** LocationsPage lists the saved locations with their weather and state, and the removed ones to restore or purge. */
export function LocationsPage({ search, onSearch }: { search: LocationsSearch; onSearch: (s: Partial<LocationsSearch>) => void }) {
  const can = useCan('locations:manage')
  const [text, setText] = React.useState(search.q ?? '')
  React.useEffect(() => {
    const t = setTimeout(() => (text !== (search.q ?? '') ? onSearch({ q: text || undefined }) : undefined), 250)
    return () => clearTimeout(t)
  }, [text, search.q, onSearch])

  return (
    <PageContainer wide>
      <PageHeader
        title="Locations"
        icon={MapPin}
        description="The places Cirrus collects weather for."
        actions={
          can && (
            <Button variant="primary" onClick={() => onSearch({ add: true })}>
              <Plus aria-hidden="true" /> Add location
            </Button>
          )
        }
      />
      <div className="mb-3 flex flex-wrap items-center gap-2">
        <div className="relative w-full max-w-xs">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted" aria-hidden="true" strokeWidth={1.75} />
          <Input type="search" aria-label="Search locations" placeholder="Search name, slug, tag…" className="pl-8" value={text} onChange={(e) => setText(e.target.value)} />
        </div>
        {can && (
          <Segmented
            size="sm"
            label="Show"
            value={search.removed ? 'removed' : 'saved'}
            onValueChange={(v) => onSearch({ removed: v === 'removed' || undefined })}
            options={[
              { value: 'saved', label: 'Saved' },
              { value: 'removed', label: 'Removed' },
            ]}
          />
        )}
      </div>
      {search.removed ? <RemovedList q={search.q} /> : <SavedList search={search} onSearch={onSearch} />}
      {search.add && can && <AddLocationDialog onClose={() => onSearch({ add: undefined })} />}
    </PageContainer>
  )
}

const matches = (l: Location, q?: string) => {
  if (!q) return true
  const s = q.toLowerCase()
  return [l.name, l.slug, l.admin, l.country, l.timezone, ...(l.tags ?? [])].some((x) => x?.toLowerCase().includes(s))
}

function parseSort(s?: string): Sort {
  if (!s) return { id: 'name', desc: false }
  const desc = s.startsWith('-')
  return { id: desc ? s.slice(1) : s, desc }
}

function SavedList({ search, onSearch }: { search: LocationsSearch; onSearch: (s: Partial<LocationsSearch>) => void }) {
  const navigate = useNavigate()
  const locations = useLocations()
  const status = useLocationStatus()
  const providers = useProviders()
  const can = useCan('locations:manage')
  const canRules = useCan('rules:read')
  const collect = useCollectNow()
  const [removing, setRemoving] = React.useState<Location>()
  const remove = useRemoveLocation()
  const sort = parseSort(search.sort)

  const rows = (() => {
    if (!locations.data) return undefined
    const list = locations.data.filter((l) => matches(l, search.q)).map((l) => ({ l, s: status(l) }))
    const key = (r: { l: Location; s: LocationStatus }): string | number => {
      switch (sort.id) {
        case 'timezone':
          return r.l.timezone
        case 'sources':
          return sourceCount(r.l, r.s)
        case 'updated':
          return r.s.lastSuccess ?? ''
        case 'warnings':
          return r.s.warnings.length
        case 'rules':
          return r.s.triggered.length
        default:
          return r.l.name.toLowerCase()
      }
    }
    list.sort((a, b) => {
      const x = key(a)
      const y = key(b)
      const c = typeof x === 'number' && typeof y === 'number' ? x - y : String(x).localeCompare(String(y))
      return sort.desc ? -c : c
    })
    return list
  })()

  if (locations.isError) return <ErrorState title="The locations could not be loaded" error={locations.error} onRetry={() => void locations.refetch()} />

  type Row = NonNullable<typeof rows>[number]
  const columns: Column<Row>[] = [
    {
      id: 'name',
      header: 'Name',
      sortable: true,
      grow: true,
      cell: ({ l }) => (
        <span className="flex min-w-0 flex-col">
          <Link to="/locations/$id" params={{ id: l.slug }} className="truncate font-medium text-primary hover:text-accent-fg" onClick={(e) => e.stopPropagation()}>
            {l.name}
          </Link>
          <span className="truncate text-meta font-normal text-muted">{[l.admin, l.country].filter(Boolean).join(', ') || l.slug}</span>
        </span>
      ),
    },
    { id: 'current', header: 'Now', cell: ({ l }) => <CurrentCell location={l} /> },
    { id: 'timezone', header: 'Time zone', sortable: true, from: 'lg', cell: ({ l }) => <span className="text-secondary md:block md:max-w-[7.5rem] md:truncate xl:max-w-none" title={l.timezone}>{l.timezone.replaceAll('_', ' ')}</span> },
    {
      id: 'source',
      header: 'Forecast source',
      from: 'xl',
      cell: ({ l }) => {
        const p = l.sources?.hourly_forecast?.[0]
        return p ? <span className="text-secondary">{providers.name(p)}</span> : <span className="text-muted">Automatic</span>
      },
    },
    { id: 'sources', header: 'Sources', sortable: true, align: 'right', from: 'xl', cell: ({ l, s }) => <span className="text-secondary tabular">{sourceCount(l, s) || MISSING}</span> },
    { id: 'updated', header: 'Updated', sortable: true, from: 'md', cell: ({ s }) => (s.lastSuccess ? <RelativeTime value={s.lastSuccess} className="text-secondary" /> : <span className="text-muted">Never</span>) },
    {
      id: 'warnings',
      header: 'Warnings',
      sortable: true,
      align: 'right',
      from: 'sm',
      cell: ({ s }) => (s.warnings.length ? <Badge tone="warning" shape="count">{s.warnings.length}</Badge> : <span className="text-faint">0</span>),
    },
    ...(canRules
      ? [
          {
            id: 'rules',
            header: 'Triggered',
            sortable: true,
            align: 'right',
            from: 'lg',
            cell: ({ s }) => (s.triggered.length ? <Badge tone="accent" shape="count">{s.triggered.length}</Badge> : <span className="text-faint">0</span>),
          } satisfies Column<Row>,
        ]
      : []),
    { id: 'health', header: 'Collection', from: 'md', cell: ({ l, s }) => <CollectionHealth location={l} status={s} /> },
    {
      id: 'actions',
      header: '',
      width: '3rem',
      align: 'right',
      cell: ({ l }) => (
        <DropdownMenu>
          <DropdownMenuTrigger asChild>
            <Button variant="ghost" size="icon-sm" aria-label={`Actions for ${l.name}`} onClick={(e) => e.stopPropagation()}>
              <MoreHorizontal aria-hidden="true" />
            </Button>
          </DropdownMenuTrigger>
          <DropdownMenuContent align="end" onClick={(e) => e.stopPropagation()}>
            <DropdownMenuItem onSelect={() => void navigate({ to: '/locations/$id', params: { id: l.slug } })}>
              <ExternalLink aria-hidden="true" /> Open
            </DropdownMenuItem>
            {can && (
              <>
                <DropdownMenuItem onSelect={() => collect.mutate(l.slug)} disabled={!l.collect}>
                  <RefreshCw aria-hidden="true" /> Collect now
                </DropdownMenuItem>
                <DropdownMenuSeparator />
                <DropdownMenuItem destructive onSelect={() => setRemoving(l)}>
                  <Trash2 aria-hidden="true" /> Remove…
                </DropdownMenuItem>
              </>
            )}
          </DropdownMenuContent>
        </DropdownMenu>
      ),
    },
  ]

  return (
    <>
      <DataTable
        label="Locations"
        columns={columns}
        rows={rows}
        rowId={(r) => r.l.id}
        onRowClick={(r) => void navigate({ to: '/locations/$id', params: { id: r.l.slug } })}
        sort={sort}
        onSortChange={(s) => onSearch({ sort: s.id === 'name' && !s.desc ? undefined : `${s.desc ? '-' : ''}${s.id}` })}
        empty={
          search.q ? (
            <EmptyState icon={Search} title="No location matches" description={`Nothing matches “${search.q}”.`} />
          ) : (
            <EmptyState
              icon={MapPin}
              title="No locations yet"
              description="Add a place to start collecting its weather."
              action={
                can && (
                  <Button variant="primary" onClick={() => onSearch({ add: true })}>
                    <Plus aria-hidden="true" /> Add location
                  </Button>
                )
              }
            />
          )
        }
      />
      {removing && <RemoveDialog location={removing} onClose={() => setRemoving(undefined)} onConfirm={() => remove.mutateAsync({ id: removing.id, name: removing.name })} />}
    </>
  )
}

/** sourceCount is the number of providers that serve a location: bound to it, or collecting for it. */
const sourceCount = (l: Location, s: LocationStatus) => new Set([...(l.bindings ?? []).map((b) => b.provider), ...s.jobs.map((j) => j.provider)]).size

function CurrentCell({ location }: { location: Location }) {
  const q = useQuery(currentQuery(location.id))
  if (q.isPending) return <span className="text-muted">…</span>
  const t = q.data?.values?.temperature
  if (!q.data || !t) return <span className="text-muted">{MISSING}</span>
  return (
    <span className="flex items-center gap-2 whitespace-nowrap">
      <ConditionIcon condition={q.data.condition} isDay={currentIsDay(q.data)} className="size-5" />
      <span className="font-medium text-primary tabular">{formatValue(t.value, t.unit, { decimals: 0 })}</span>
      <span className="hidden truncate text-meta font-normal text-muted 2xl:inline">{q.data.condition_text || conditionLabel(q.data.condition)}</span>
    </span>
  )
}

/** CollectionHealth sums up the collection jobs of a location. */
export function CollectionHealth({ location, status }: { location: Location; status: LocationStatus }) {
  if (!location.collect) return <span className="text-muted">Paused</span>
  if (status.jobs.length === 0) return <span className="text-muted">No jobs</span>
  if (status.failingJobs.length) {
    const worst = status.failingJobs.reduce((a, b) => (b.consecutive_failures > a.consecutive_failures ? b : a))
    return (
      <Tooltip content={`${status.failingJobs.length} of ${status.jobs.length} jobs failing; ${worst.provider} ${worst.capability.replaceAll('_', ' ')}: ${worst.last_error ?? 'failed'}`}>
        <span className="inline-flex items-center gap-1 text-warning-fg">
          <AlertTriangle className="size-3.5" aria-hidden="true" /> {status.failingJobs.length} failing
        </span>
      </Tooltip>
    )
  }
  return <span className="text-success-fg">OK</span>
}

/** RemoveDialog explains what removing a location keeps. */
export function RemoveDialog({ location, onClose, onConfirm }: { location: Location; onClose: () => void; onConfirm: () => Promise<unknown> }) {
  return (
    <ConfirmDialog
      open
      onOpenChange={(o) => !o && onClose()}
      tone="danger"
      title={`Remove ${location.name}?`}
      description={
        <>
          Cirrus stops collecting its weather and hides it. Its history is kept: add a location with the slug <code className="font-mono">{location.slug}</code> again, or restore it from the removed locations, to bring it back with its history.
        </>
      }
      confirmLabel="Remove"
      onConfirm={onConfirm}
    />
  )
}

function RemovedList({ q }: { q?: string }) {
  const removed = useQuery(locationsQuery({ removed: true }))
  const restore = useRestoreLocation()
  const remove = useRemoveLocation()
  const [purging, setPurging] = React.useState<Location>()
  if (removed.isError) return <ErrorState title="The removed locations could not be loaded" error={removed.error} onRetry={() => void removed.refetch()} />
  // The API's removed=true includes the removed locations; it does not leave the others out.
  const rows = removed.data?.filter((l) => !!l.removed_at && matches(l, q))
  const columns: Column<Location>[] = [
    {
      id: 'name',
      header: 'Name',
      cell: (l) => (
        <span className="flex flex-col">
          <span className="font-medium text-primary">{l.name}</span>
          <span className="font-mono text-meta font-normal text-muted">{l.slug}</span>
        </span>
      ),
    },
    { id: 'place', header: 'Place', from: 'md', cell: (l) => <span className="text-secondary">{[l.admin, l.country].filter(Boolean).join(', ') || MISSING}</span> },
    { id: 'removed', header: 'Removed', cell: (l) => (l.removed_at ? <RelativeTime value={l.removed_at} className="text-secondary" /> : MISSING) },
    {
      id: 'actions',
      header: '',
      align: 'right',
      cell: (l) => (
        <span className="inline-flex gap-1">
          <Button size="sm" onClick={() => restore.mutate(l)} disabled={restore.isPending}>
            <RotateCcw aria-hidden="true" /> Restore
          </Button>
          <Button size="sm" variant="ghost" className="text-danger-fg" onClick={() => setPurging(l)}>
            <Trash2 aria-hidden="true" /> Delete history…
          </Button>
        </span>
      ),
    },
  ]
  return (
    <>
      <p className="mb-3 text-meta font-normal text-muted">Removed locations are not collected and are hidden everywhere else. Restoring one brings it back with its history and settings.</p>
      <DataTable label="Removed locations" columns={columns} rows={rows} rowId={(l) => l.id} empty={<EmptyState icon={Copy} title="No removed locations" description="Locations you remove appear here, with their history, until you delete it." />} />
      {purging && <PurgeDialog location={purging} onClose={() => setPurging(undefined)} onConfirm={() => remove.mutateAsync({ id: purging.id, name: purging.name, purge: true })} />}
    </>
  )
}

/** PurgeDialog deletes the history of a removed location for good, after its slug is typed. */
export function PurgeDialog({ location, onClose, onConfirm }: { location: Location; onClose: () => void; onConfirm: () => Promise<unknown> }) {
  const [typed, setTyped] = React.useState('')
  const [busy, setBusy] = React.useState(false)
  const id = React.useId()
  return (
    <ConfirmLike
      title={`Delete ${location.name} for good?`}
      onClose={onClose}
      busy={busy}
      confirmDisabled={typed !== location.slug}
      onConfirm={async () => {
        setBusy(true)
        try {
          await onConfirm()
          onClose()
        } finally {
          setBusy(false)
        }
      }}
    >
      <p className="text-[13px] text-secondary">
        This deletes its observations, forecasts, snapshots and statistics. They cannot be brought back, and a location added later with the same slug starts empty.
      </p>
      <label htmlFor={id} className="mt-3 block text-meta text-secondary">
        Type <code className="font-mono text-primary">{location.slug}</code> to confirm
      </label>
      <Input id={id} className="mt-1 font-mono" autoComplete="off" autoCapitalize="none" spellCheck={false} value={typed} onChange={(e) => setTyped(e.target.value)} />
    </ConfirmLike>
  )
}

function ConfirmLike({ title, children, onClose, onConfirm, busy, confirmDisabled }: { title: string; children: React.ReactNode; onClose: () => void; onConfirm: () => void; busy: boolean; confirmDisabled: boolean }) {
  return (
    <Dialog open onOpenChange={(o) => !o && !busy && onClose()}>
      <DialogContent title={title} size="sm" role="alertdialog">
        <form
          onSubmit={(e) => {
            e.preventDefault()
            if (!confirmDisabled) onConfirm()
          }}
        >
          {children}
          <DialogFooter className="mt-4">
            <Button onClick={onClose} disabled={busy}>
              Cancel
            </Button>
            <Button type="submit" variant="danger" disabled={busy || confirmDisabled}>
              {busy ? 'Deleting…' : 'Delete history'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}
