import { AlertTriangle, Ban, Check, Circle, CircleDot, KeyRound, MapPinOff, Sigma } from 'lucide-react'
import { Tooltip } from '@/components/ui/tooltip'
import type { Job, Location, Provider, ProviderType } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { capabilityLabel, MISSING } from '@/features/weather/format'
import { HealthBadge } from '@/features/weather/status'
import { CAPABILITIES, cellOf, type Cell, type CellState } from './matrix'

const LOOK: Record<CellState, { label: string; icon: typeof Check; className: string }> = {
  collecting: { label: 'Collecting', icon: CircleDot, className: 'text-success-fg' },
  supported: { label: 'Available', icon: Check, className: 'text-secondary' },
  derived: { label: 'Derived', icon: Sigma, className: 'text-secondary' },
  failing: { label: 'Failing', icon: AlertTriangle, className: 'text-danger-fg' },
  credentials: { label: 'Needs key', icon: KeyRound, className: 'text-warning-fg' },
  region: { label: 'Not here', icon: MapPinOff, className: 'text-muted' },
  off: { label: 'Off', icon: Ban, className: 'text-muted' },
  'not-collecting': { label: 'Not collected', icon: Circle, className: 'text-muted' },
  unsupported: { label: '', icon: Circle, className: 'text-muted' },
}

interface Column {
  key: string
  name: string
  type?: ProviderType
  provider?: Provider
}

/**
 * CapabilityMatrix shows what each provider can give this location: one row
 * per capability, one column per provider instance (and per supported
 * provider kind that is not set up). Each cell says why, on hover or focus.
 */
export function CapabilityMatrix({ location, providers, types, jobs }: { location: Location; providers: Provider[]; types: ProviderType[]; jobs: Job[] }) {
  const columns: Column[] = [
    ...providers.map((p) => ({ key: p.id, name: p.name, provider: p, type: types.find((t) => t.type === p.type) })),
    ...types.filter((t) => !providers.some((p) => p.type === t.type)).map((t) => ({ key: t.type, name: t.name, type: t })),
  ]
  const rows = CAPABILITIES.filter((c) => columns.some((col) => col.type?.capabilities?.some((s) => s.capability === c)))
  return (
    // eslint-disable-next-line jsx-a11y/no-noninteractive-tabindex -- a scrolling region has to be reachable by keyboard
    <div role="region" aria-label="What each provider offers this location" tabIndex={0} className="relative overflow-x-auto rounded-lg border border-subtle bg-surface outline-none focus-visible:ring-[3px] focus-visible:ring-accent/25">
      <table className="w-full border-separate border-spacing-0 text-[13px]" aria-label="What each provider offers this location">
        <thead>
          <tr>
            <th scope="col" className="sticky left-0 z-10 h-auto border-b border-subtle bg-surface px-3 py-2 text-left text-micro text-muted">
              Capability
            </th>
            {columns.map((c) => (
              <th key={c.key} scope="col" className="border-b border-subtle px-3 py-2 text-left align-bottom md:max-xl:px-2">
                <span className={cn('block font-medium whitespace-nowrap md:max-xl:whitespace-normal', c.provider ? 'text-primary' : 'text-muted')}>{c.name}</span>
                <span className="mt-0.5 flex flex-wrap items-center gap-1 text-micro font-normal text-muted">
                  {!c.provider ? 'not set up' : !c.provider.enabled ? 'off' : <HealthBadge health={c.provider.health} />}
                </span>
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((cap) => (
            <tr key={cap} className="group">
              <th scope="row" className="sticky left-0 z-10 border-b border-subtle bg-surface px-3 py-1.5 text-left font-normal whitespace-nowrap text-secondary group-last:border-b-0">
                {capabilityLabel(cap)}
              </th>
              {columns.map((c) => (
                <td key={c.key} className="border-b border-subtle px-3 py-1.5 group-last:border-b-0 md:max-xl:px-2">
                  <MatrixCell cell={cellOf(cap, c.type, c.provider, location, jobs)} />
                </td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      <p className="border-t border-subtle px-3 py-2 text-micro font-normal text-muted">
        Coverage is inferred from collection jobs, bindings and each provider&apos;s stated area; the server does not report it per location.
      </p>
    </div>
  )
}

function MatrixCell({ cell }: { cell: Cell }) {
  if (cell.state === 'unsupported')
    return (
      <span className="text-muted">
        <span aria-hidden="true">{MISSING}</span>
        <span className="sr-only">Not offered</span>
      </span>
    )
  const look = LOOK[cell.state]
  const Icon = look.icon
  return (
    <Tooltip content={cell.reason}>
      <button type="button" className={cn('inline-flex cursor-default items-center gap-1.5 rounded-xs whitespace-nowrap', look.className)}>
        <Icon aria-hidden="true" className="size-3.5" />
        {look.label}
        <span className="sr-only">: {cell.reason}</span>
      </button>
    </Tooltip>
  )
}
