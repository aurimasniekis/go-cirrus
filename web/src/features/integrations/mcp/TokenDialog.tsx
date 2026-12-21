import { Button } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { Dialog, DialogContent, DialogFooter } from '@/components/ui/dialog'
import { formatDate } from '@/lib/format'
import { authHeader, claudeCodeCommand, claudeDesktopConfig, isSet, mcpEndpoint } from '../helpers'
import { Code } from '../parts'

/** TokenDialog shows an MCP token once, with what to paste into Claude Code, Claude Desktop or Foreman. A click beside it does not close it. */
export function TokenDialog({ client, token, expires, onClose }: { client: string; token: string; expires?: string; onClose: () => void }) {
  const origin = window.location.origin
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        title="Copy the token now"
        description={`It is shown only once. Anyone who has it can ask Cirrus what ${client} may ask${isSet(expires) ? `, until ${formatDate(expires)}` : ''}. It reaches /mcp and /agent/v1 only.`}
        size="xl"
        onInteractOutside={(e) => e.preventDefault()}
      >
        <div className="flex flex-col gap-4">
          <CodeBlock caption="Token" code={token} copyLabel="Copy token" />
          <CodeBlock caption="Claude Code" code={claudeCodeCommand(origin, token)} copyLabel="Copy command" />
          <CodeBlock caption="Claude Desktop (claude_desktop_config.json)" code={claudeDesktopConfig(origin, token)} copyLabel="Copy configuration" />
          <p className="text-[13px] leading-5 text-muted">
            Foreman and other clients: the address <Code>{mcpEndpoint(origin)}</Code> (Streamable HTTP) with the header <Code>{authHeader('<token>')}</Code>. The snippets stay on the
            MCP access tab with this token until you leave the page.
          </p>
        </div>
        <DialogFooter>
          <Button variant="primary" onClick={onClose}>
            I have copied it
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  )
}
