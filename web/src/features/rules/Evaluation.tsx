import { Check, CircleHelp, X } from 'lucide-react'
import type { MetricInfo, RuleCondition, RuleEvaluation } from '@/lib/api/types'
import { formatValue, MISSING } from '@/features/weather/format'
import { cn } from '@/lib/utils'
import { canonicalSymbol, describeCondition, fromDefinition } from './definition'

/** describeStored says a stored condition in words, its threshold in the unit it was written in. */
export function describeStored(c: RuleCondition, metrics?: readonly MetricInfo[]) {
  const d = fromDefinition({ match: 'all', conditions: [c] }).conditions[0]
  return d ? describeCondition(d, metrics) : ''
}

const MET = {
  yes: { icon: Check, label: 'Met', className: 'bg-success-soft text-success-fg' },
  no: { icon: X, label: 'Not met', className: 'bg-surface-hover text-secondary' },
  unknown: { icon: CircleHelp, label: 'Unknown', className: 'bg-warning-soft text-warning-fg' },
}

/** MetMark shows true, false or unknown; unknown is never shown as false. */
export function MetMark({ met, className }: { met: boolean | null | undefined; className?: string }) {
  const m = met === true ? MET.yes : met === false ? MET.no : MET.unknown
  const Icon = m.icon
  return (
    <span className={cn('inline-flex h-5 shrink-0 items-center gap-1 rounded-xs px-1.5 text-micro font-medium', m.className, className)}>
      <Icon className="size-3" aria-hidden="true" />
      {m.label}
    </span>
  )
}

/**
 * EvaluationList shows why a rule held or not: each condition with its result,
 * value, source and reason. `conditions` is the definition evaluated; results
 * come in its order, which tells the unit of each value.
 */
export function EvaluationList({ evaluation, conditions, metrics }: { evaluation: RuleEvaluation; conditions?: readonly RuleCondition[] | null; metrics?: readonly MetricInfo[] }) {
  const items = evaluation.conditions ?? []
  if (!items.length) return <p className="text-meta font-normal text-muted">No conditions were evaluated.</p>
  return (
    <ul className="flex flex-col divide-y divide-subtle rounded-md border border-subtle">
      {items.map((r, i) => {
        const c = conditions?.[i]
        const info = c?.metric ? metrics?.find((m) => m.key === c.metric) : undefined
        const hasValue = r.value !== undefined && r.value !== null
        return (
          <li key={i} className="flex flex-col gap-1 px-3 py-2">
            <div className="flex items-start gap-2">
              <MetMark met={r.met} className="mt-px" />
              <span className="min-w-0 flex-1 text-[13px] leading-5 text-primary">{r.condition || (c ? describeStored(c, metrics) : MISSING)}</span>
            </div>
            <p className="flex flex-wrap gap-x-3 pl-0.5 text-meta font-normal text-muted">
              {(hasValue || (c && c.source !== 'alerts' && !(c.conditions ?? []).length)) && (
                <span>
                  Value <span className="text-secondary tabular">{hasValue ? formatValue(r.value, info ? canonicalSymbol(info.quantity) : '') : MISSING}</span>
                  {info && hasValue && ' (canonical unit)'}
                </span>
              )}
              {r.source && (
                <span>
                  Source <span className="text-secondary">{r.source}</span>
                </span>
              )}
              {r.reason && <span className="text-secondary">{r.reason}</span>}
            </p>
          </li>
        )
      })}
    </ul>
  )
}
