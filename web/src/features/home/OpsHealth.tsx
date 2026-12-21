import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Activity } from 'lucide-react'
import { jobsQuery, providersQuery, pulseStatusQuery, ruleStatesQuery } from '@/lib/api/queries'
import type { Job } from '@/lib/api/types'
import { useCan } from '@/lib/session'
import { cn } from '@/lib/utils'

/** isStale tells a job whose last success is older than three of its intervals (at least an hour). */
export function isStale(j: Job, now = Date.now()): boolean {
  if (!j.last_success_at) return !!j.last_run_at
  return now - Date.parse(j.last_success_at) > Math.max(3 * j.interval_seconds, 3600) * 1000
}

/**
 * OpsHealth is one quiet line on whether Cirrus is working: providers,
 * collection jobs, the Pulse connection and triggered rules. Problems link to
 * where they can be looked at.
 */
export function OpsHealth() {
  const providers = useQuery(providersQuery)
  const jobs = useQuery(jobsQuery())
  const canRules = useCan('rules:read')
  const canPulse = useCan('publishing:read')
  const canProviders = useCan('settings:read')
  const rules = useQuery({ ...ruleStatesQuery(), enabled: canRules })
  const pulse = useQuery({ ...pulseStatusQuery, enabled: canPulse })

  const enabled = (providers.data ?? []).filter((p) => p.enabled)
  const badProviders = enabled.filter((p) => !p.usable || p.health === 'failing' || p.health === 'degraded')
  const failing = (jobs.data ?? []).filter((j) => j.consecutive_failures > 0)
  const stale = (jobs.data ?? []).filter((j) => j.consecutive_failures === 0 && isStale(j))
  const triggered = (rules.data ?? []).filter((s) => s.state === 'active').length
  const p = pulse.data

  const items: { key: string; text: string; tone: 'ok' | 'warn' | 'bad' | 'muted'; to?: string; search?: Record<string, unknown> }[] = []
  if (providers.data)
    items.push(
      badProviders.length
        ? { key: 'providers', text: `${badProviders.length} of ${enabled.length} providers with problems: ${badProviders.map((x) => x.name).join(', ')}`, tone: 'bad', to: canProviders ? '/settings/providers' : undefined }
        : { key: 'providers', text: enabled.length ? `${enabled.length} providers working` : 'No providers enabled', tone: enabled.length ? 'ok' : 'warn', to: canProviders ? '/settings/providers' : undefined },
    )
  if (jobs.data)
    items.push(
      failing.length || stale.length
        ? { key: 'jobs', text: [failing.length && `${failing.length} jobs failing`, stale.length && `${stale.length} stale`].filter(Boolean).join(', '), tone: failing.length ? 'bad' : 'warn', to: canProviders ? '/settings/collection' : undefined }
        : { key: 'jobs', text: `${jobs.data.length} collection jobs on time`, tone: 'ok', to: canProviders ? '/settings/collection' : undefined },
    )
  if (canPulse && p && p.state !== 'disabled')
    items.push({
      key: 'pulse',
      text: p.state === 'connected' ? `Pulse connected${p.pending ? `, ${p.pending} waiting` : ''}` : p.state === 'connecting' ? 'Pulse connecting' : `Pulse: ${p.error || p.last_error || 'error'}`,
      tone: p.state === 'connected' ? (p.dead ? 'warn' : 'ok') : p.state === 'connecting' ? 'warn' : 'bad',
      to: '/integrations',
    })
  if (canRules && rules.data) items.push({ key: 'rules', text: triggered ? `${triggered} ${triggered === 1 ? 'rule' : 'rules'} triggered` : 'No rule triggered', tone: triggered ? 'warn' : 'muted', to: '/rules' })

  if (items.length === 0) return null
  return (
    <section aria-label="System health" className="flex flex-wrap items-center gap-x-4 gap-y-1.5 rounded-lg border border-subtle px-4 py-2.5 text-meta font-normal">
      <Activity className="size-3.5 text-muted" aria-hidden="true" />
      {items.map((i) => {
        const body = (
          <span className="inline-flex items-center gap-1.5">
            <span className={cn('size-1.5 rounded-full', i.tone === 'ok' && 'bg-success', i.tone === 'warn' && 'bg-warning', i.tone === 'bad' && 'bg-danger', i.tone === 'muted' && 'bg-strong')} aria-hidden="true" />
            <span className={cn(i.tone === 'bad' ? 'text-danger-fg' : i.tone === 'warn' ? 'text-warning-fg' : 'text-muted')}>{i.text}</span>
          </span>
        )
        return i.to ? (
          <Link key={i.key} to={i.to} className="rounded-xs hover:underline">
            {body}
          </Link>
        ) : (
          <span key={i.key}>{body}</span>
        )
      })}
    </section>
  )
}
