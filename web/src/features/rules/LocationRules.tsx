import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { BellRing, Pencil, Plus } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { formatDateTimeIn, MISSING } from '@/features/weather/format'
import { useLocations } from '@/features/weather/hooks'
import { RuleStateBadge } from '@/features/weather/status'
import { ruleStatesQuery, rulesQuery } from '@/lib/api/queries'
import { useCan } from '@/lib/session'
import { appliesTo, OwnThresholds, RuleSeverityBadge, stateRank } from './parts'

/** LocationRules lists the rules watching one location, with their state there. */
export function LocationRules({ location }: { location: string }) {
  const canRead = useCan('rules:read')
  const manage = useCan('rules:manage')
  const rules = useQuery({ ...rulesQuery, enabled: canRead })
  const states = useQuery({ ...ruleStatesQuery({ location }), enabled: canRead })
  const { data: locations, prefs } = useLocations()
  const tz = locations?.find((l) => l.slug === location)?.timezone ?? prefs?.timezone
  const when = (v?: string) => (v ? formatDateTimeIn(v, tz, prefs) : MISSING)

  if (!canRead) return <p className="text-[13px] text-muted">Your role cannot see rules.</p>
  if (rules.isPending) return <Skeleton className="h-32" />
  if (rules.isError) return <ErrorState title="The rules could not be loaded" error={rules.error} onRetry={() => void rules.refetch()} />

  const stateOf = new Map((states.data ?? []).map((s) => [s.rule, s]))
  const list = rules.data
    .filter((r) => appliesTo(r, location))
    .sort((a, b) => stateRank(stateOf.get(a.slug)?.state ?? 'unknown') - stateRank(stateOf.get(b.slug)?.state ?? 'unknown') || a.name.localeCompare(b.name))

  const newRule = manage && (
    <Button asChild size="sm" variant={list.length ? 'secondary' : 'primary'}>
      <Link to="/rules/$id" params={{ id: 'new' }} search={{ location }}>
        <Plus aria-hidden="true" /> New rule
      </Link>
    </Button>
  )

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <OwnThresholds className="max-w-prose" />
        {list.length > 0 && newRule}
      </div>
      {list.length === 0 ? (
        <EmptyState icon={BellRing} title="No rules watch this location." description="A rule with no locations watches every saved location; one that names others does not apply here." action={newRule} />
      ) : (
        <ul aria-label="Rules for this location" className="divide-y divide-subtle overflow-hidden rounded-lg border border-subtle bg-surface">
          {list.map((r) => {
            const s = stateOf.get(r.slug)
            return (
              <li key={r.id} className="flex items-start gap-3 px-4 py-3">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2">
                    <Link to="/rules/$id" params={{ id: r.slug }} className="text-item text-primary hover:underline">
                      {r.name}
                    </Link>
                    {r.enabled ? s ? <RuleStateBadge state={s.state} /> : <Badge>Not evaluated</Badge> : <Badge>Off</Badge>}
                    <RuleSeverityBadge severity={r.severity} />
                  </div>
                  <p className="mt-0.5 text-[13px] leading-5 text-secondary">{(r.summary ?? []).join(r.definition.match === 'any' ? ' or ' : ' and ') || MISSING}</p>
                  <p className="mt-0.5 flex flex-wrap gap-x-3 text-meta font-normal text-muted">
                    <span>
                      Last triggered <span className="tabular">{when(s?.last_triggered_at)}</span>
                    </span>
                    <span>
                      Evaluated <span className="tabular">{when(s?.last_evaluated_at)}</span>
                    </span>
                    {s && s.trigger_count > 0 && <span>Triggered {s.trigger_count}×</span>}
                    {(r.locations ?? []).length === 0 && <span>Watches all locations</span>}
                  </p>
                </div>
                {manage && (
                  <Button asChild variant="ghost" size="icon-sm">
                    <Link to="/rules/$id" params={{ id: r.slug }} aria-label={`Edit ${r.name}`} title={`Edit ${r.name}`}>
                      <Pencil aria-hidden="true" />
                    </Link>
                  </Button>
                )}
              </li>
            )
          })}
        </ul>
      )}
    </div>
  )
}
