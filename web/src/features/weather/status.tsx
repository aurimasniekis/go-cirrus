import { Badge } from '@/components/ui/badge'
import { Chip } from '@/components/ui/chip'
import { Tooltip } from '@/components/ui/tooltip'
import type { AlertSeverity, AlertStatus, Freshness, ProviderHealth, RuleStateName } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { classificationDescription, classificationLabel, isMeasured } from './format'

type Tone = 'neutral' | 'success' | 'warning' | 'danger' | 'accent'

const FRESHNESS: Record<Freshness, { label: string; tone: Tone; description: string }> = {
  fresh: { label: 'Fresh', tone: 'success', description: 'Within the expected update interval' },
  stale: { label: 'Stale', tone: 'warning', description: 'Late, but still usable' },
  expired: { label: 'Expired', tone: 'danger', description: 'Too old to use for now; kept for history' },
  unavailable: { label: 'No data', tone: 'neutral', description: 'Nothing collected yet' },
}

/** FreshnessBadge says how current data is. Fresh data is the normal case, so `quiet` shows nothing for it. */
export function FreshnessBadge({ freshness, quiet }: { freshness: Freshness | undefined; quiet?: boolean }) {
  if (!freshness || (quiet && freshness === 'fresh')) return null
  const f = FRESHNESS[freshness]
  return (
    <Tooltip content={f.description}>
      <Badge tone={f.tone} tabIndex={0}>
        {f.label}
      </Badge>
    </Tooltip>
  )
}

export const freshnessLabel = (f: Freshness | undefined) => (f ? FRESHNESS[f].label : 'Unknown')

/** ClassificationChip says whether a value was measured, modeled or forecast. */
export function ClassificationChip({ classification, className }: { classification: string | undefined; className?: string }) {
  if (!classification) return null
  return (
    <Tooltip content={classificationDescription(classification)}>
      <Chip tone={isMeasured(classification) ? 'success' : 'neutral'} className={className} tabIndex={0}>
        {classificationLabel(classification)}
      </Chip>
    </Tooltip>
  )
}

const HEALTH: Record<ProviderHealth, { label: string; tone: Tone; dot: string }> = {
  ok: { label: 'Healthy', tone: 'success', dot: 'bg-success' },
  degraded: { label: 'Degraded', tone: 'warning', dot: 'bg-warning' },
  failing: { label: 'Failing', tone: 'danger', dot: 'bg-danger' },
  unknown: { label: 'Not checked yet', tone: 'neutral', dot: 'bg-muted' },
}

/** HealthBadge is the health of a provider instance. */
export function HealthBadge({ health }: { health: ProviderHealth }) {
  const h = HEALTH[health] ?? HEALTH.unknown
  return (
    <Badge tone={h.tone}>
      <span aria-hidden="true" className={cn('size-1.5 rounded-full', h.dot)} />
      {h.label}
    </Badge>
  )
}

export const healthLabel = (h: ProviderHealth) => (HEALTH[h] ?? HEALTH.unknown).label

const SEVERITY: Record<AlertSeverity, { label: string; tone: Tone; bar: string }> = {
  extreme: { label: 'Extreme', tone: 'danger', bar: 'bg-danger' },
  severe: { label: 'Severe', tone: 'danger', bar: 'bg-danger' },
  moderate: { label: 'Moderate', tone: 'warning', bar: 'bg-warning' },
  minor: { label: 'Minor', tone: 'warning', bar: 'bg-warning' },
  unknown: { label: 'Unknown severity', tone: 'neutral', bar: 'bg-muted' },
}

/** SeverityBadge is the severity of an official warning, as issued. */
export function SeverityBadge({ severity }: { severity: AlertSeverity }) {
  const s = SEVERITY[severity] ?? SEVERITY.unknown
  return (
    <Badge tone={s.tone} className={severity === 'moderate' ? 'bg-ember-soft text-ember-fg' : undefined}>
      {s.label}
    </Badge>
  )
}

/** severityLabel names a severity, as the badge does. */
export const severityLabel = (severity: AlertSeverity) => (SEVERITY[severity] ?? SEVERITY.unknown).label

/** severityTone is the colour family of a severity's badge. */
export const severityTone = (severity: AlertSeverity) => (SEVERITY[severity] ?? SEVERITY.unknown).tone

/** severityBar is the colour of the edge of a warning's card. */
export const severityBar = (severity: AlertSeverity) => (SEVERITY[severity] ?? SEVERITY.unknown).bar

/** Order of severities, most serious first. */
export const severityRank = (s: AlertSeverity) => ['extreme', 'severe', 'moderate', 'minor', 'unknown'].indexOf(s)

const ALERT_STATUS: Record<AlertStatus, { label: string; tone: Tone; description: string }> = {
  upcoming: { label: 'Upcoming', tone: 'accent', description: 'Issued, not yet in effect' },
  active: { label: 'In effect', tone: 'danger', description: 'In effect now' },
  expired: { label: 'Expired', tone: 'neutral', description: 'Past its expiry time' },
  ended: { label: 'Ended', tone: 'neutral', description: 'Ended by the issuer' },
  cancelled: { label: 'Cancelled', tone: 'neutral', description: 'Cancelled by the issuer' },
  superseded: { label: 'Superseded', tone: 'neutral', description: 'Replaced by a newer message of the issuer' },
  withdrawn: { label: 'No longer in feed', tone: 'neutral', description: 'The feed stopped carrying it; the issuer did not cancel it' },
}

/** AlertStatusBadge is where a warning is in its life. `withdrawn` is kept apart from `cancelled`: only the issuer cancels. */
export function AlertStatusBadge({ status }: { status: AlertStatus }) {
  const s = ALERT_STATUS[status] ?? { label: status, tone: 'neutral' as const, description: '' }
  return (
    <Tooltip content={s.description}>
      <Badge tone={s.tone} tabIndex={0}>
        {s.label}
      </Badge>
    </Tooltip>
  )
}

const RULE_STATE: Record<RuleStateName, { label: string; tone: Tone; description: string }> = {
  active: { label: 'Triggered', tone: 'danger', description: 'The conditions hold' },
  pending: { label: 'Pending', tone: 'warning', description: 'The conditions hold, but not yet for long enough' },
  inactive: { label: 'Clear', tone: 'success', description: 'The conditions do not hold' },
  unknown: { label: 'Unknown', tone: 'neutral', description: 'Data to decide is missing or too old' },
}

/** RuleStateBadge is a rule's state at a location. */
export function RuleStateBadge({ state }: { state: RuleStateName | string }) {
  const s = RULE_STATE[state as RuleStateName] ?? { label: state || 'None', tone: 'neutral' as const, description: '' }
  return (
    <Tooltip content={s.description}>
      <Badge tone={s.tone} tabIndex={0}>
        {s.label}
      </Badge>
    </Tooltip>
  )
}

export const ruleStateLabel = (s: string) => RULE_STATE[s as RuleStateName]?.label ?? s
