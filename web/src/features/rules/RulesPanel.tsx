import * as React from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { BellRing, Ellipsis, Pencil, Play, Plus, Radio, Search, Trash2 } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button, IconButton } from '@/components/ui/button'
import { Chip } from '@/components/ui/chip'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { RelativeTime } from '@/components/ui/time'
import { useLocations } from '@/features/weather/hooks'
import { RuleStateBadge } from '@/features/weather/status'
import { ruleStatesQuery, rulesQuery } from '@/lib/api/queries'
import type { Rule, RuleState } from '@/lib/api/types'
import { useCan } from '@/lib/session'
import { useDeleteRule, useEvaluateRules, useSetEnabled } from './actions'
import { latest, locationNames, OwnThresholds, RuleSeverityBadge, stateRank } from './parts'

/** RulesPanel lists the weather rules with their state at each location. */
export function RulesPanel() {
  const rules = useQuery(rulesQuery)
  const states = useQuery(ruleStatesQuery())
  const { data: locations } = useLocations()
  const manage = useCan('rules:manage')
  const evaluate = useEvaluateRules()
  const [q, setQ] = React.useState('')
  const names = locationNames(locations)
  const byRule = React.useMemo(() => {
    const m = new Map<string, RuleState[]>()
    for (const s of states.data ?? []) m.set(s.rule, [...(m.get(s.rule) ?? []), s])
    return m
  }, [states.data])

  const list = (rules.data ?? []).filter((r) => !q.trim() || `${r.name} ${r.slug} ${r.description} ${(r.summary ?? []).join(' ')}`.toLowerCase().includes(q.trim().toLowerCase()))

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <OwnThresholds className="max-w-prose" />
        <div className="flex items-center gap-2">
          {manage && (
            <Button size="sm" onClick={() => evaluate.mutate()} disabled={evaluate.isPending || !rules.data?.length}>
              <Play aria-hidden="true" /> {evaluate.isPending ? 'Evaluating…' : 'Evaluate now'}
            </Button>
          )}
          {manage && (
            <Button asChild size="sm" variant="primary">
              <Link to="/rules/$id" params={{ id: 'new' }}>
                <Plus aria-hidden="true" /> New rule
              </Link>
            </Button>
          )}
        </div>
      </div>
      {(rules.data?.length ?? 0) > 4 && (
        <div className="relative max-w-xs">
          <Search className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted" aria-hidden="true" />
          <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Find a rule" aria-label="Find a rule" className="pl-8" />
        </div>
      )}
      {rules.isPending && <Skeleton className="h-40" />}
      {rules.isError && <ErrorState title="The rules could not be loaded" error={rules.error} onRetry={() => void rules.refetch()} />}
      {rules.data?.length === 0 && (
        <EmptyState
          icon={BellRing}
          tone="accent"
          title="No weather rules yet"
          description="A rule watches the forecast or the observations for conditions you choose, such as rain in the next two hours, and can publish an event when they hold."
          action={
            manage && (
              <Button asChild variant="primary">
                <Link to="/rules/$id" params={{ id: 'new' }}>
                  <Plus aria-hidden="true" /> New rule
                </Link>
              </Button>
            )
          }
        />
      )}
      {list.length > 0 && (
        <ul aria-label="Weather rules" className="divide-y divide-subtle overflow-hidden rounded-lg border border-subtle bg-surface">
          {list.map((r) => (
            <RuleRow key={r.id} rule={r} states={byRule.get(r.slug) ?? []} names={names} manage={manage} />
          ))}
        </ul>
      )}
      {rules.data && rules.data.length > 0 && list.length === 0 && <p className="text-[13px] text-muted">No rule matches “{q}”.</p>}
    </div>
  )
}

function RuleRow({ rule: r, states, names, manage }: { rule: Rule; states: RuleState[]; names: Record<string, string>; manage: boolean }) {
  const navigate = useNavigate()
  const setEnabled = useSetEnabled()
  const remove = useDeleteRule()
  const [confirm, setConfirm] = React.useState(false)
  const sorted = [...states].sort((a, b) => stateRank(a.state) - stateRank(b.state) || (names[a.location] ?? a.location).localeCompare(names[b.location] ?? b.location))
  const evaluated = latest(states.map((s) => s.last_evaluated_at))
  const triggered = latest(states.map((s) => s.last_triggered_at))
  const summary = r.summary ?? []
  const id = React.useId()

  return (
    <li className="flex flex-col gap-3 px-4 py-3.5 md:flex-row md:items-start md:gap-6" aria-labelledby={id}>
      <div className="min-w-0 flex-1">
        <div className="flex flex-wrap items-center gap-2">
          <Link id={id} to="/rules/$id" params={{ id: r.slug }} className="text-item text-primary hover:underline">
            {r.name}
          </Link>
          <RuleSeverityBadge severity={r.severity} />
          {!r.enabled && <Badge>Off</Badge>}
          {r.publish && (
            <Chip tone="mcp" icon={Radio} title="Triggered and resolved events go to Pulse and webhooks">
              Publishes
            </Chip>
          )}
        </div>
        <p className="mt-1 text-[13px] leading-5 text-secondary">
          {summary.length ? summary.join(r.definition.match === 'any' ? ' or ' : ' and ') : <span className="text-muted">No conditions</span>}
        </p>
        <p className="mt-1 flex flex-wrap gap-x-1.5 text-meta font-normal text-muted">
          <span>{(r.locations ?? []).length === 0 ? 'All saved locations' : (r.locations ?? []).map((l) => names[l] ?? l).join(', ')}</span>
          <span aria-hidden="true">·</span>
          <span>
            Evaluated <RelativeTime value={evaluated} />
          </span>
          <span aria-hidden="true">·</span>
          <span>{triggered ? <>Last triggered <RelativeTime value={triggered} /></> : 'Never triggered'}</span>
        </p>
      </div>
      <div className="flex min-w-0 flex-wrap items-center gap-1.5 md:max-w-[40%] md:justify-end">
        {sorted.length === 0 && <span className="text-meta font-normal text-muted">{r.enabled ? 'Not evaluated yet' : 'Off'}</span>}
        {sorted.map((s) => (
          <span key={s.location} className="inline-flex items-center gap-1 rounded-sm border border-subtle bg-elevated py-0.5 pr-0.5 pl-1.5 text-meta font-normal text-secondary">
            <Link to="/locations/$id" params={{ id: s.location }} className="hover:text-primary hover:underline">
              {names[s.location] ?? s.location}
            </Link>
            <RuleStateBadge state={s.state} />
          </span>
        ))}
      </div>
      {manage && (
        <div className="flex shrink-0 items-center gap-2 md:pt-0.5">
          <Switch checked={r.enabled} disabled={setEnabled.isPending} onCheckedChange={(enabled) => setEnabled.mutate({ rule: r, enabled })} aria-label={`${r.name} is on`} />
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <IconButton label={`Actions for ${r.name}`} icon={<Ellipsis />} size="icon-sm" />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              <DropdownMenuItem onSelect={() => void navigate({ to: '/rules/$id', params: { id: r.slug } })}>
                <Pencil aria-hidden="true" /> Edit
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => void navigate({ to: '/rules', search: { tab: 'history', rule: r.slug } })}>
                <BellRing aria-hidden="true" /> History
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem destructive onSelect={() => setConfirm(true)}>
                <Trash2 aria-hidden="true" /> Remove
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      )}
      <ConfirmDialog
        open={confirm}
        onOpenChange={setConfirm}
        tone="danger"
        title={`Remove ${r.name}?`}
        description="Its states and history go with it. Events it published stay in the event log."
        confirmLabel="Remove rule"
        onConfirm={() => remove.mutateAsync(r)}
      />
    </li>
  )
}
