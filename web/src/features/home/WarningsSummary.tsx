import * as React from 'react'
import { ChevronDown, TriangleAlert } from 'lucide-react'
import { Chip } from '@/components/ui/chip'
import type { Alert, AlertSeverity, Preferences } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { AlertCard } from '@/features/weather/AlertCard'
import { formatDateTimeIn } from '@/features/weather/format'
import { Attribution } from '@/features/weather/providers'
import { AlertStatusBadge, SeverityBadge, severityLabel, severityRank, severityTone } from '@/features/weather/status'

/**
 * Warnings at least this serious are shown expanded, above the summary;
 * every other warning waits in the collapsed summary box. Change it here.
 */
export const EXPANDED_MIN_SEVERITY: AlertSeverity = 'severe'

/** isExpandedByDefault says whether a warning is serious enough to show in full. */
export function isExpandedByDefault(a: Pick<Alert, 'severity'>): boolean {
  const rank = severityRank(a.severity)
  return rank >= 0 && rank <= severityRank(EXPANDED_MIN_SEVERITY)
}

const chipTone = (s: AlertSeverity) => (severityTone(s) === 'danger' ? 'danger' : severityTone(s) === 'warning' ? 'warning' : 'neutral')

/** MeteoAlarm's colours: moderate is orange, minor is yellow (the warning tone). */
const chipClass = (s: AlertSeverity) => (s === 'moderate' ? 'border-ember/30 bg-ember-soft text-ember-fg' : undefined)

/** severityCounts counts warnings per severity, most serious first. */
export function severityCounts(list: readonly Alert[]): { severity: AlertSeverity; count: number }[] {
  const counts = new Map<AlertSeverity, number>()
  for (const a of list) counts.set(a.severity, (counts.get(a.severity) ?? 0) + 1)
  return [...counts].map(([severity, count]) => ({ severity, count })).sort((a, b) => severityRank(a.severity) - severityRank(b.severity))
}

/**
 * WarningsSummary is the official warnings in force, kept short: the serious
 * ones in full, the rest in one collapsed box that opens into compact rows.
 * The MeteoAlarm attribution stays visible in the box, and each warning keeps
 * its issuer, time of issue and notice in its card.
 */
export function WarningsSummary({ alerts, locationNames, prefs, showLocations }: { alerts: readonly Alert[]; locationNames?: Record<string, string>; prefs?: Preferences; showLocations?: boolean }) {
  const loud = alerts.filter(isExpandedByDefault)
  const quiet = alerts.filter((a) => !isExpandedByDefault(a))
  if (alerts.length === 0) return null
  const notices = [...new Set(alerts.map((a) => a.notice).filter((n): n is string => !!n))]
  return (
    <section aria-labelledby="home-warnings" className="flex flex-col gap-2">
      <h2 id="home-warnings" className="text-section text-primary">
        Warnings in force
      </h2>
      {loud.map((a) => (
        <AlertCard key={a.id} alert={a} locationNames={locationNames} compact hideNotice />
      ))}
      {quiet.length > 0 ? (
        <SummaryBox more={loud.length > 0} alerts={quiet} locationNames={locationNames} prefs={prefs} showLocations={showLocations} />
      ) : null}
      {/* The provider's notice and attribution, once for the section, open box or closed. */}
      <div className="flex flex-col gap-1">
        {notices.map((n) => (
          <p key={n} className="text-micro leading-4 font-normal text-muted">
            {n}
          </p>
        ))}
        <Attribution attributions={alerts.map((a) => a.attribution)} />
      </div>
    </section>
  )
}

function SummaryBox({ alerts, more, locationNames, prefs, showLocations }: { more?: boolean; alerts: readonly Alert[]; locationNames?: Record<string, string>; prefs?: Preferences; showLocations?: boolean }) {
  const [open, setOpen] = React.useState(false)
  const id = React.useId()
  const counts = severityCounts(alerts)
  return (
    <div className="overflow-hidden rounded-lg border border-subtle bg-surface">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen((o) => !o)}
        className="flex w-full flex-wrap items-center gap-x-2 gap-y-1 px-3 py-2 text-left hover:bg-surface-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent"
      >
        <TriangleAlert className="size-4 shrink-0 text-warning-fg" aria-hidden="true" />
        <span className="text-item text-primary">
          {alerts.length} {more ? 'more ' : ''}{alerts.length === 1 ? 'warning' : 'warnings'}
        </span>
        <span className="flex flex-wrap items-center gap-1">
          {counts.map((c) => (
            <Chip key={c.severity} tone={chipTone(c.severity)} className={chipClass(c.severity)}>
              {c.count} {severityLabel(c.severity).toLowerCase()}
            </Chip>
          ))}
        </span>
        <span className="ml-auto inline-flex items-center gap-1 text-meta text-accent-fg">
          {open ? 'Hide' : 'Show'}
          <ChevronDown className={cn('size-4 transition-transform', open && 'rotate-180')} aria-hidden="true" />
        </span>
      </button>
      <div id={id} hidden={!open}>
        {open && (
          <ul className="divide-y divide-subtle border-t border-subtle">
            {alerts.map((a) => (
              <WarningRow key={a.id} alert={a} locationNames={locationNames} prefs={prefs} showLocations={showLocations} />
            ))}
          </ul>
        )}
      </div>
    </div>
  )
}

/** WarningRow is one warning on a line (severity, event, validity, state) that opens into its full card. */
function WarningRow({ alert: a, locationNames, prefs, showLocations }: { alert: Alert; locationNames?: Record<string, string>; prefs?: Preferences; showLocations?: boolean }) {
  const [open, setOpen] = React.useState(false)
  const id = React.useId()
  const tz = prefs?.timezone
  const from = a.onset ?? a.effective
  const where = showLocations ? (a.locations ?? []).map((l) => locationNames?.[l.location] ?? l.location).join(', ') : ''
  return (
    <li>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={id}
        onClick={() => setOpen((o) => !o)}
        className="flex w-full flex-wrap items-center gap-x-2 gap-y-0.5 px-3 py-1.5 text-left text-[13px] hover:bg-surface-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-accent"
      >
        <SeverityBadge severity={a.severity} />
        <span className="min-w-0 flex-1 truncate font-medium text-primary">
          {a.event || a.headline}
          {where && <span className="font-normal text-muted"> · {where}</span>}
        </span>
        <AlertStatusBadge status={a.status} />
        <ChevronDown className={cn('size-4 shrink-0 text-muted transition-transform', open && 'rotate-180')} aria-hidden="true" />
        <span className="basis-full text-meta font-normal text-secondary tabular">
          {from ? formatDateTimeIn(from, tz, prefs) : 'Now'} – {a.expires ? formatDateTimeIn(a.expires, tz, prefs) : 'until further notice'}
        </span>
      </button>
      <div id={id} hidden={!open} className="px-3 pb-2">
        {open && <AlertCard alert={a} locationNames={locationNames} hideNotice />}
      </div>
    </li>
  )
}
