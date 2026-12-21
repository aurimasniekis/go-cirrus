import { useQuery } from '@tanstack/react-query'
import { ArrowRight, X } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { CodeBlock, CopyButton } from '@/components/ui/code-block'
import { ErrorState, Skeleton } from '@/components/ui/feedback'
import { KVList } from '@/components/ui/kv-list'
import { Notice } from '@/components/ui/notice'
import { SettingsSection } from '@/features/settings/SettingsPage'
import { mcpClientsQuery, mcpToolsQuery } from '@/lib/api/queries'
import { formatCount } from '@/lib/format'
import { useFreshToken } from './fresh-token'
import { authHeader, claudeCodeCommand, claudeDesktopConfig, groupTools, mcpEndpoint } from './helpers'
import { RequestsTable } from './mcp/RequestsTable'
import { Code } from './parts'

/** McpAccessPanel is how to connect an assistant to Cirrus: the endpoint, ready-made snippets, the tools and who uses them. */
export function McpAccessPanel({ onClients, onRequests }: { onClients: () => void; onRequests: () => void }) {
  const origin = window.location.origin
  const endpoint = mcpEndpoint(origin)
  const { fresh, setFresh } = useFreshToken()
  const token = fresh?.token
  const clients = useQuery(mcpClientsQuery)
  const enabled = (clients.data ?? []).filter((c) => c.enabled).length

  return (
    <div className="flex flex-col gap-8">
      <SettingsSection title="Endpoint" description="Assistants such as Claude Desktop, Claude Code and Foreman ask Cirrus about the weather at your places over MCP.">
        <div className="flex flex-col gap-4">
          <KVList
            labelWidth="8rem"
            items={[
              {
                label: 'Address',
                value: (
                  <span className="flex min-w-0 flex-wrap items-center gap-2">
                    <code className="font-mono text-[13px] break-all text-primary">{endpoint}</code>
                    <CopyButton text={endpoint} label="Copy address" iconOnly />
                  </span>
                ),
              },
              { label: 'Transport', value: 'Streamable HTTP' },
              { label: 'Authentication', value: <Code>{authHeader('<token of an MCP client>')}</Code> },
              { label: 'Agent API', value: <Code>{`${origin}/agent/v1`}</Code> },
            ]}
          />
          <Notice>
            <p>
              <span className="font-medium">Read-only.</span> Every tool reads; managing Cirrus stays in the web interface, API and Terraform.
            </p>
            <p className="mt-1">
              An MCP token is not an API token. It reaches <Code>/mcp</Code> and <Code>/agent/v1</Code> only, and is refused everywhere else.
            </p>
          </Notice>
        </div>
      </SettingsSection>

      <SettingsSection
        title="Connect"
        description={
          token ? (
            <>
              The snippets carry the token just issued for <span className="font-medium text-secondary">{fresh.client}</span>. It is kept only while this page is open.
            </>
          ) : (
            <>
              Replace <Code>cirrus_mcp_…</Code> with a client&apos;s token. Tokens are shown once, when a client is created or a token issued under Clients.
            </>
          )
        }
        actions={
          token && (
            <Button size="sm" variant="ghost" onClick={() => setFresh(undefined)}>
              <X aria-hidden="true" /> Forget token
            </Button>
          )
        }
        bare
      >
        <div className="flex flex-col gap-4">
          <CodeBlock caption="Claude Code" code={claudeCodeCommand(origin, token)} copyLabel="Copy command" />
          <div className="flex flex-col gap-1.5">
            <CodeBlock caption="Claude Desktop (claude_desktop_config.json)" code={claudeDesktopConfig(origin, token)} copyLabel="Copy configuration" />
            <p className="text-meta font-normal text-muted">
              Or in Claude Desktop, Settings → Connectors → Add custom connector, with the address above and the token as a bearer header.
            </p>
          </div>
          <div className="flex flex-col gap-1.5">
            <CodeBlock caption="Foreman (MCP server)" code={`URL     ${endpoint}\nHeader  ${authHeader(token ?? '<token>')}`} copyLabel="Copy" />
            <p className="text-meta font-normal text-muted">Add an MCP server with this URL and header. A Pulse trigger on a rule event can then start a task that asks Cirrus for details.</p>
          </div>
        </div>
      </SettingsSection>

      <Tools />

      <SettingsSection
        title="Clients"
        description={
          clients.data
            ? `${formatCount(clients.data.length)} ${clients.data.length === 1 ? 'client' : 'clients'}, ${formatCount(enabled)} enabled.`
            : 'Each assistant gets its own token, locations and limits.'
        }
        actions={
          <>
            <Button size="sm" onClick={onClients}>
              Clients <ArrowRight aria-hidden="true" />
            </Button>
            <Button size="sm" onClick={onRequests}>
              All requests <ArrowRight aria-hidden="true" />
            </Button>
          </>
        }
        bare
      >
        <RequestsTable clients={clients.data} limit={5} compact />
      </SettingsSection>
    </div>
  )
}

function Tools() {
  const tools = useQuery(mcpToolsQuery)
  const groups = groupTools(tools.data ?? [])
  return (
    <SettingsSection
      title="Tools"
      description={
        <>
          {tools.data ? `${tools.data.length} tools. ` : ''}A client can be limited to some of them. A missing value is unknown, not zero; forecasts are compared, never averaged; warnings
          are quoted as issued.
        </>
      }
      bare
    >
      {tools.isPending && <Skeleton className="h-48" />}
      {tools.isError && <ErrorState title="The tools could not be loaded" error={tools.error} onRetry={() => void tools.refetch()} className="py-6" />}
      {tools.data && (
        <div className="grid gap-4 md:grid-cols-2">
          {groups.map((g) => (
            <section key={g.label} aria-label={g.label} className="rounded-lg border border-subtle bg-surface">
              <h3 className="flex items-center justify-between border-b border-subtle px-3 py-2 text-meta text-secondary">
                {g.label} <Badge shape="count">{g.tools.length}</Badge>
              </h3>
              <ul className="divide-y divide-subtle">
                {g.tools.map((t) => (
                  <li key={t.name} className="px-3 py-2">
                    <p className="font-mono text-[12.5px] text-primary">{t.name}</p>
                    {t.description && <p className="text-meta font-normal text-muted">{t.description}</p>}
                  </li>
                ))}
              </ul>
            </section>
          ))}
        </div>
      )}
    </SettingsSection>
  )
}
