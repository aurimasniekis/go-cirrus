import * as React from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { RefreshCw } from 'lucide-react'
import { ConnectionDot } from '@/components/shell/UserMenu'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DataTable, type Column } from '@/components/ui/data-table'
import { ErrorState } from '@/components/ui/feedback'
import { KVList } from '@/components/ui/kv-list'
import { RelativeTime } from '@/components/ui/time'
import { HealthStatus } from '@/features/settings/HealthStatus'
import { SettingsPage, SettingsSection } from '@/features/settings/SettingsPage'
import { HealthBadge } from '@/features/weather/status'
import { healthQuery, providersQuery, pulseStatusQuery } from '@/lib/api/queries'
import type { HealthCheck, Provider, PulseStatus } from '@/lib/api/types'
import { useConnection } from '@/lib/connection'
import { formatCount } from '@/lib/format'
import { requirePermission } from '@/lib/require'
import { useCan } from '@/lib/session'

export const Route = createFileRoute('/_app/settings/health')({ beforeLoad: requirePermission('settings:read'), component: Health })

/** What each check of the server looks at. */
const CHECK_NAMES: Record<string, string> = { database: 'Database', data: 'Data directory', disk: 'Free disk space', pulse: 'Pulse connection' }

const columns: Column<HealthCheck>[] = [
  { id: 'name', header: 'Check', width: '11rem', cell: (c) => <span className="font-medium text-primary">{CHECK_NAMES[c.name] ?? c.name}</span> },
  { id: 'status', header: 'Status', width: '7rem', cell: (c) => <HealthStatus status={c.status} required={c.required} /> },
  { id: 'detail', header: 'Detail', className: 'break-words', cell: (c) => c.detail || c.code || (c.required ? '—' : 'Not required to serve requests') },
  { id: 'took', header: 'Took', align: 'right', width: '6rem', from: 'sm', className: 'tabular', cell: (c) => (c.duration_ms === undefined ? '—' : `${c.duration_ms < 10 ? c.duration_ms.toFixed(1) : Math.round(c.duration_ms)} ms`) },
]

function Health() {
  const q = useQuery(healthQuery)
  const conn = useConnection()
  const publishing = useCan('publishing:read')
  const [busy, setBusy] = React.useState(false)
  const refresh = async () => {
    setBusy(true)
    await q.refetch()
    setBusy(false)
  }
  return (
    <SettingsPage
      title="System Health"
      description="What the server checks about itself. The page updates every 15 seconds."
      actions={
        <Button onClick={() => void refresh()} disabled={busy}>
          <RefreshCw aria-hidden="true" /> Refresh
        </Button>
      }
    >
      {q.isError && !q.data ? (
        <ErrorState title="The checks could not be loaded" error={q.error} onRetry={() => void refresh()} />
      ) : (
        <>
          <SettingsSection title="Overview">
            <KVList
              items={[
                { label: 'Server', value: q.data ? <HealthStatus status={q.data.status} /> : '…' },
                { label: 'Last checked', value: <RelativeTime value={q.data?.checked_at} /> },
                {
                  label: 'Live updates',
                  value: (
                    <span className="inline-flex items-center gap-2">
                      <ConnectionDot state={conn.state} /> {conn.label}
                    </span>
                  ),
                },
              ]}
            />
          </SettingsSection>
          <SettingsSection title="Checks" bare>
            <DataTable label="Checks" columns={columns} rows={q.data ? (q.data.checks ?? []) : undefined} rowId={(c) => c.name} />
          </SettingsSection>
          <ProviderHealth />
          {publishing && <Delivery />}
        </>
      )}
    </SettingsPage>
  )
}

const providerColumns: Column<Provider>[] = [
  {
    id: 'name',
    header: 'Provider',
    cell: (p) => (
      <span className="min-w-0">
        <span className="block truncate font-medium text-primary">{p.name}</span>
        <span className="block truncate font-mono text-micro font-normal text-muted">{p.slug}</span>
      </span>
    ),
  },
  {
    id: 'health',
    header: 'Health',
    width: '8rem',
    cell: (p) => (!p.enabled ? <Badge tone="neutral">Disabled</Badge> : !p.usable ? <Badge tone="danger">Not usable</Badge> : <HealthBadge health={p.health} />),
  },
  { id: 'success', header: 'Last success', width: '8rem', from: 'sm', cell: (p) => <RelativeTime value={p.last_success_at} /> },
  {
    id: 'error',
    header: 'Last error',
    from: 'md',
    className: 'break-words',
    cell: (p) =>
      p.problem && p.enabled ? (
        <span className="text-danger-fg">{p.problem}</span>
      ) : p.last_error ? (
        <span>
          {p.consecutive_failures > 0 && <span className="text-danger-fg">{p.consecutive_failures}× </span>}
          {p.last_error} <span className="text-muted">· <RelativeTime value={p.last_error_at} /></span>
        </span>
      ) : (
        <span className="text-muted">—</span>
      ),
  },
]

/** ProviderHealth shows how each weather provider answers lately. */
function ProviderHealth() {
  const q = useQuery(providersQuery)
  return (
    <SettingsSection title="Weather providers" description="How each provider answered lately. Check one or change it under Weather Providers." bare>
      {q.isError ? (
        <ErrorState title="The providers could not be loaded" error={q.error} onRetry={() => void q.refetch()} className="py-6" />
      ) : (
        <DataTable label="Weather providers" columns={providerColumns} rows={q.data} rowId={(p) => p.id} />
      )}
    </SettingsSection>
  )
}

const PULSE_STATE: Record<PulseStatus['state'], { label: string; tone: 'neutral' | 'warning' | 'success' | 'danger' }> = {
  disabled: { label: 'Off', tone: 'neutral' },
  connecting: { label: 'Connecting', tone: 'warning' },
  connected: { label: 'Connected', tone: 'success' },
  error: { label: 'Failing', tone: 'danger' },
}

/** Delivery summarises the outbox that feeds Pulse. */
function Delivery() {
  const q = useQuery(pulseStatusQuery)
  const s = q.data
  return (
    <SettingsSection title="Event delivery" description="Events wait in the outbox until Pulse takes them; webhooks have their own deliveries under MCP & Events.">
      {q.isError ? (
        <ErrorState title="The Pulse status could not be loaded" error={q.error} onRetry={() => void q.refetch()} className="py-4" />
      ) : (
        <KVList
          items={[
            { label: 'Pulse', value: s ? <Badge tone={PULSE_STATE[s.state].tone}>{PULSE_STATE[s.state].label}</Badge> : '…' },
            ...(s?.url && s.state !== 'disabled' ? [{ label: 'Server', value: <span className="font-mono text-[12.5px]">{s.url}</span> }] : []),
            { label: 'Waiting in the outbox', value: s ? formatCount(s.pending) : '…' },
            { label: 'Published', value: s ? formatCount(s.published) : '…' },
            { label: 'Given up', value: s ? <span className={s.dead ? 'text-danger-fg' : undefined}>{formatCount(s.dead)}</span> : '…' },
            ...(s?.error || s?.last_error ? [{ label: 'Last error', value: <span className="break-words text-danger-fg">{s.error || s.last_error}</span> }] : []),
          ]}
        />
      )}
    </SettingsSection>
  )
}
