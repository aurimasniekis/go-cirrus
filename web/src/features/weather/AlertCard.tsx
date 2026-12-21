import * as React from 'react'
import { Link } from '@tanstack/react-router'
import { ChevronDown, ExternalLink, MapPin } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Segmented } from '@/components/ui/segmented'
import type { Alert } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { formatDateTimeIn } from './format'
import { usePrefs } from './hooks'
import { Attribution } from './providers'
import { AlertStatusBadge, SeverityBadge, severityBar } from './status'

/**
 * AlertCard shows an official warning as it was issued: its text verbatim, in
 * the languages the feed carries, with the issuer, the time of issue, the
 * provider's notice and a link to the source. Cirrus never rewrites it.
 */
export function AlertCard({
  alert,
  locationNames,
  compact,
  hideNotice,
  className,
}: {
  alert: Alert
  /** Location names by slug, to name the places it covers. */
  locationNames?: Record<string, string>
  /** Only headline, validity and issuer, with the text behind a toggle. */
  compact?: boolean
  /** Leave out the provider's notice because the page shows it once for several cards. */
  hideNotice?: boolean
  className?: string
}) {
  const prefs = usePrefs()
  const tz = prefs?.timezone
  const [open, setOpen] = React.useState(!compact)
  const texts = [{ language: alert.language || 'original', headline: alert.headline, description: alert.description, instruction: alert.instruction, event: alert.event }, ...(alert.translations ?? [])]
  const [lang, setLang] = React.useState(texts[0]!.language)
  const text = texts.find((t) => t.language === lang) ?? texts[0]!
  const id = React.useId()
  const from = alert.onset ?? alert.effective
  const places = (alert.locations ?? []).map((l) => ({ slug: l.location, name: locationNames?.[l.location] ?? l.location, match: l.match }))

  return (
    <article aria-labelledby={`${id}-title`} className={cn('relative overflow-hidden rounded-lg border border-subtle bg-surface', className)}>
      <span aria-hidden="true" className={cn('absolute inset-y-0 left-0 w-1', severityBar(alert.severity))} />
      <div className="flex flex-col gap-2 py-3 pr-4 pl-5">
        <div className="flex flex-wrap items-center gap-1.5">
          <SeverityBadge severity={alert.severity} />
          <AlertStatusBadge status={alert.status} />
          {alert.type && <span className="text-meta font-normal text-muted">{alert.type}</span>}
          {alert.msg_type && alert.msg_type !== 'Alert' && <span className="text-meta font-normal text-muted">· {alert.msg_type}</span>}
        </div>
        <h3 id={`${id}-title`} className="text-item text-primary" lang={text.language !== 'original' ? text.language : undefined}>
          {text.headline || text.event || alert.event}
        </h3>
        <dl className="grid grid-cols-[auto_minmax(0,1fr)] gap-x-3 gap-y-0.5 text-meta font-normal">
          <dt className="text-muted">Valid</dt>
          <dd className="text-secondary">
            {from ? formatDateTimeIn(from, tz, prefs) : 'Now'} – {alert.expires ? formatDateTimeIn(alert.expires, tz, prefs) : 'until further notice'}
          </dd>
          <dt className="text-muted">Issued by</dt>
          <dd className="text-secondary">
            {alert.sender || alert.authority}
            {alert.sender && alert.authority && alert.authority !== alert.sender && <span className="text-muted"> via {alert.authority}</span>}
          </dd>
          <dt className="text-muted">Issued</dt>
          <dd className="text-secondary">{formatDateTimeIn(alert.sent, tz, prefs)}</dd>
          {places.length > 0 && (
            <>
              <dt className="text-muted">Locations</dt>
              <dd className="flex flex-wrap gap-x-2 text-secondary">
                {places.map((p) => (
                  <Link key={p.slug} to="/locations/$id" params={{ id: p.slug }} className="inline-flex items-center gap-1 hover:text-primary hover:underline" title={`Matched by ${p.match}`}>
                    <MapPin className="size-3" aria-hidden="true" strokeWidth={1.75} />
                    {p.name}
                  </Link>
                ))}
              </dd>
            </>
          )}
          {(alert.areas ?? []).length > 0 && (
            <>
              <dt className="text-muted">Area</dt>
              <dd className="text-secondary">{(alert.areas ?? []).map((a) => a.description).join('; ')}</dd>
            </>
          )}
        </dl>

        {compact && (text.description || text.instruction) && (
          <Button variant="link" size="sm" className="self-start text-meta" aria-expanded={open} onClick={() => setOpen((o) => !o)}>
            {open ? 'Hide the full text' : 'Show the full text'}
            <ChevronDown className={cn('transition-transform', open && 'rotate-180')} aria-hidden="true" />
          </Button>
        )}
        {open && (
          <div className="flex flex-col gap-2">
            {texts.length > 1 && (
              <Segmented size="sm" label="Language of the warning" value={lang} onValueChange={setLang} options={texts.map((t) => ({ value: t.language, label: t.language.toUpperCase() }))} className="self-start" />
            )}
            {text.description && (
              <p className="text-[13px] leading-5 whitespace-pre-line text-primary" lang={text.language !== 'original' ? text.language : undefined}>
                {text.description}
              </p>
            )}
            {text.instruction && (
              <div>
                <p className="text-micro text-muted">Instructions</p>
                <p className="text-[13px] leading-5 whitespace-pre-line text-secondary" lang={text.language !== 'original' ? text.language : undefined}>
                  {text.instruction}
                </p>
              </div>
            )}
          </div>
        )}
        {alert.notice && !hideNotice && <p className="rounded-sm bg-surface-hover px-2 py-1.5 text-micro leading-4 font-normal text-muted">{alert.notice}</p>}
        <div className="flex flex-wrap items-center justify-between gap-2">
          <Attribution attributions={[alert.attribution]} />
          {alert.web && (
            <a href={alert.web} target="_blank" rel="noreferrer noopener" className="inline-flex items-center gap-1 text-meta text-accent-fg hover:underline">
              Source <ExternalLink className="size-3" aria-hidden="true" />
              <span className="sr-only">(opens in a new tab)</span>
            </a>
          )}
        </div>
      </div>
    </article>
  )
}

/** sortAlerts puts in-force warnings first, most severe first, then the newest. */
export function sortAlerts(list: readonly Alert[]): Alert[] {
  const rank = (s: Alert['severity']) => ['extreme', 'severe', 'moderate', 'minor', 'unknown'].indexOf(s)
  const live = (a: Alert) => (a.status === 'active' ? 0 : a.status === 'upcoming' ? 1 : 2)
  return [...list].sort((a, b) => live(a) - live(b) || rank(a.severity) - rank(b.severity) || Date.parse(b.sent) - Date.parse(a.sent))
}
