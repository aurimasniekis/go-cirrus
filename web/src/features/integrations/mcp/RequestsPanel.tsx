import { useQuery } from '@tanstack/react-query'
import { NativeSelect } from '@/components/ui/input'
import { mcpClientsQuery } from '@/lib/api/queries'
import { PanelHeading } from '../parts'
import { RequestsTable } from './RequestsTable'

/** RequestsPanel is the log of MCP tool calls, of every client or one. */
export function RequestsPanel({ client, onClient }: { client?: string; onClient: (id: string | undefined) => void }) {
  const clients = useQuery(mcpClientsQuery)
  return (
    <section aria-labelledby="mcp-requests" className="flex flex-col gap-4">
      <PanelHeading
        id="mcp-requests"
        title="Requests"
        description="The latest 100 tool calls, newest first: tool, outcome and duration. Answers are never stored."
        actions={
          <NativeSelect aria-label="Client" value={client ?? ''} onChange={(e) => onClient(e.target.value || undefined)} className="w-56">
            <option value="">All clients</option>
            {(clients.data ?? []).map((c) => (
              <option key={c.id} value={c.id}>
                {c.name}
              </option>
            ))}
          </NativeSelect>
        }
      />
      <RequestsTable client={client} clients={clients.data} limit={100} />
    </section>
  )
}
