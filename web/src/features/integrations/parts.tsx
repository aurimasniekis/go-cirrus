import * as React from 'react'
import { Badge } from '@/components/ui/badge'
import { Switch } from '@/components/ui/switch'
import { Tooltip } from '@/components/ui/tooltip'
import { formatDateTimeIn } from '@/features/weather/format'
import { usePrefs } from '@/features/weather/hooks'
import type { McpRequest } from '@/lib/api/types'
import { relativeTime } from '@/lib/format'
import { isSet } from './helpers'

/** useStamp writes an instant in the preferred zone and 12/24-hour format: "21 Dec, 14:05". */
export function useStamp() {
  const prefs = usePrefs()
  return React.useCallback((v: string | null | undefined) => formatDateTimeIn(isSet(v) ? v : undefined, prefs?.timezone, prefs), [prefs])
}

/** When is "3 min ago", with the moment in the preferred format beside it as a tooltip; `empty` when not set. */
export function When({ value, empty = 'Never', className }: { value: string | null | undefined; empty?: string; className?: string }) {
  const stamp = useStamp()
  if (!isSet(value)) return <span className="text-muted">{empty}</span>
  return (
    <Tooltip content={stamp(value)}>
      <time dateTime={value} className={className}>
        {relativeTime(value)}
      </time>
    </Tooltip>
  )
}

/** Stamp is an instant written out in the preferred format; `empty` when not set. */
export function Stamp({ value, empty = '—', className }: { value: string | null | undefined; empty?: string; className?: string }) {
  const stamp = useStamp()
  if (!isSet(value)) return <span className="text-muted">{empty}</span>
  return (
    <time dateTime={value} className={className ?? 'tabular'}>
      {stamp(value)}
    </time>
  )
}

/** EnabledBadge is the on/off state of a client or webhook. */
export const EnabledBadge = ({ enabled }: { enabled: boolean }) => (enabled ? <Badge tone="success">Enabled</Badge> : <Badge>Disabled</Badge>)

const DELIVERY: Record<string, { label: string; tone: 'neutral' | 'success' | 'warning' | 'danger' }> = {
  pending: { label: 'Pending', tone: 'neutral' },
  succeeded: { label: 'Delivered', tone: 'success' },
  failed: { label: 'Retrying', tone: 'warning' },
  dead: { label: 'Given up', tone: 'danger' },
}

/** DeliveryStatus is the state of one webhook delivery, or of a webhook's last one. */
export function DeliveryStatus({ status }: { status: string }) {
  if (!status) return <span className="text-muted">—</span>
  const s = DELIVERY[status] ?? { label: status, tone: 'neutral' as const }
  return <Badge tone={s.tone}>{s.label}</Badge>
}

/** OutcomeBadge is how an MCP request ended: fine, refused by the client's limits, or failed. */
export function OutcomeBadge({ r }: { r: Pick<McpRequest, 'outcome' | 'status'> }) {
  const ok = r.outcome === 'ok'
  const tone = ok ? 'success' : r.status >= 500 ? 'danger' : 'warning'
  return (
    <Badge tone={tone}>
      {ok ? 'OK' : (r.outcome || 'unknown').replaceAll('_', ' ')}
      {!ok && r.status > 0 && <span className="font-mono tabular"> {r.status}</span>}
    </Badge>
  )
}

/** PanelHeading is the title row of a section of a tab, with its actions on the right. */
export function PanelHeading({ id, title, description, actions }: { id: string; title: string; description?: React.ReactNode; actions?: React.ReactNode }) {
  return (
    <div className="flex flex-wrap items-end justify-between gap-3">
      <div className="min-w-0">
        <h2 id={id} className="text-section text-primary">
          {title}
        </h2>
        {description && <p className="mt-0.5 max-w-prose text-[13px] leading-5 text-muted">{description}</p>}
      </div>
      {actions && <div className="flex shrink-0 flex-wrap items-center gap-2">{actions}</div>}
    </div>
  )
}

/** Code is inline code in running text. */
export const Code = ({ children }: { children: React.ReactNode }) => <code className="font-mono text-[12.5px] break-words text-secondary">{children}</code>

/** SwitchRow is a switch with its label and an explanation under it. */
export function SwitchRow({ id, label, hint, checked, onChange, disabled }: { id: string; label: string; hint?: React.ReactNode; checked: boolean; onChange: (v: boolean) => void; disabled?: boolean }) {
  return (
    <div className="flex items-start gap-3">
      <Switch id={id} checked={checked} onCheckedChange={onChange} disabled={disabled} className="mt-0.5" aria-describedby={hint ? `${id}-hint` : undefined} />
      <div className="min-w-0">
        <label htmlFor={id} className="text-[13px] font-medium text-primary">
          {label}
        </label>
        {hint && (
          <p id={`${id}-hint`} className="text-meta font-normal text-muted">
            {hint}
          </p>
        )}
      </div>
    </div>
  )
}
