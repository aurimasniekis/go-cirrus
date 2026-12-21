import { Info } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import type { Location, Rule, RuleState, RuleStateName } from '@/lib/api/types'
import { cn } from '@/lib/utils'

/** Rule severities, for consumers of events; never an official warning level. */
export const RULE_SEVERITIES: { value: Rule['severity']; label: string }[] = [
  { value: 'info', label: 'Info' },
  { value: 'minor', label: 'Minor' },
  { value: 'moderate', label: 'Moderate' },
  { value: 'severe', label: 'Severe' },
  { value: 'extreme', label: 'Extreme' },
]

const SEVERITY_TONE: Record<Rule['severity'], 'neutral' | 'accent' | 'warning' | 'danger'> = { info: 'neutral', minor: 'accent', moderate: 'warning', severe: 'danger', extreme: 'danger' }

/** RuleSeverityBadge is how serious the owner says a trigger is. */
export function RuleSeverityBadge({ severity }: { severity: Rule['severity'] }) {
  return <Badge tone={SEVERITY_TONE[severity] ?? 'neutral'}>{RULE_SEVERITIES.find((s) => s.value === severity)?.label ?? severity}</Badge>
}

/** States from the most to the least urgent. */
const ORDER: RuleStateName[] = ['active', 'pending', 'unknown', 'inactive']
export const stateRank = (s: string) => {
  const i = ORDER.indexOf(s as RuleStateName)
  return i < 0 ? ORDER.length : i
}

/** worstState is the most urgent state of a rule across its locations. */
export function worstState(states: readonly RuleState[]): RuleStateName | undefined {
  return [...states].sort((a, b) => stateRank(a.state) - stateRank(b.state))[0]?.state
}

/** latest is the newest of some times. */
export function latest(times: (string | undefined)[]): string | undefined {
  return times.filter((t): t is string => !!t).sort((a, b) => Date.parse(b) - Date.parse(a))[0]
}

/** appliesTo tells whether a rule watches a location: no locations means every saved one. */
export const appliesTo = (rule: Pick<Rule, 'locations'>, slug: string) => (rule.locations ?? []).length === 0 || (rule.locations ?? []).includes(slug)

/** locationNames maps slugs to names. */
export const locationNames = (list: readonly Location[] | undefined): Record<string, string> => Object.fromEntries((list ?? []).map((l) => [l.slug, l.name]))

/** OwnThresholds reminds that rules are the owner's own conditions, not official warnings. */
export function OwnThresholds({ className }: { className?: string }) {
  return (
    <p className={cn('flex items-start gap-1.5 text-meta font-normal text-muted', className)}>
      <Info className="mt-px size-3.5 shrink-0" strokeWidth={1.75} aria-hidden="true" />
      <span>Rules are your own thresholds on the forecast and observations. They are never official warnings, which come only from the issuing weather services.</span>
    </p>
  )
}
