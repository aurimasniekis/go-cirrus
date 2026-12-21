import { useQuery } from '@tanstack/react-query'
import { Activity } from 'lucide-react'
import { DataTable, type Column } from '@/components/ui/data-table'
import { EmptyState, ErrorState } from '@/components/ui/feedback'
import { mcpRequestsQuery } from '@/lib/api/queries'
import type { McpClient, McpRequest } from '@/lib/api/types'
import { formatDuration } from '@/lib/format'
import { OutcomeBadge, Stamp } from '../parts'

/** RequestsTable is the recent requests of one client, or of every client with a column naming it. */
export function RequestsTable({ client, clients, limit = 50, compact }: { client?: string; clients?: McpClient[]; limit?: number; compact?: boolean }) {
  const q = useQuery(mcpRequestsQuery(client, limit))
  const names = new Map((clients ?? []).map((c) => [c.id, c.name]))
  const columns: Column<McpRequest>[] = [
    { id: 'at', header: 'Time', width: '8.5rem', cell: (r) => <Stamp value={r.at} className="tabular text-secondary" /> },
    ...(client
      ? []
      : [
          {
            id: 'client',
            header: 'Client',
            width: '11rem',
            cell: (r: McpRequest) => <span className="block truncate text-mcp-fg">{names.get(r.client_id) ?? <span className="font-mono text-micro text-muted">{r.client_id}</span>}</span>,
          },
        ]),
    { id: 'tool', header: 'Tool', cell: (r) => <span className="block truncate font-mono text-[12.5px] text-primary">{r.tool || <span className="text-muted">—</span>}</span> },
    { id: 'outcome', header: 'Outcome', width: '9.5rem', cell: (r) => <OutcomeBadge r={r} /> },
    { id: 'duration', header: 'Took', width: '5rem', align: 'right', from: 'sm', cell: (r) => <span className="tabular">{formatDuration(r.duration_ms)}</span> },
    ...(compact
      ? []
      : [
          {
            id: 'request',
            header: 'Request',
            width: '9rem',
            from: 'lg' as const,
            cell: (r: McpRequest) => (
              <span className="block truncate font-mono text-micro text-muted" title={r.request_id}>
                {r.request_id || '—'}
              </span>
            ),
          },
        ]),
  ]
  if (q.isError) return <ErrorState title="The requests could not be loaded" error={q.error} onRetry={() => void q.refetch()} className="py-8" />
  return (
    <DataTable
      label={client ? 'Requests of the client' : 'Requests of MCP clients'}
      columns={columns}
      rows={q.data}
      rowId={(r) => r.request_id || `${r.at}-${r.tool}-${r.client_id}`}
      empty={<EmptyState icon={Activity} title="No requests yet" description="Tool calls are listed here as clients make them: tool, outcome and duration, never answers." className="py-10" />}
    />
  )
}
