import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { ShieldCheck, TriangleAlert } from 'lucide-react'
import { DataTable, type Column } from '@/components/ui/data-table'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { Field } from '@/components/ui/field'
import { NativeSelect } from '@/components/ui/input'
import { KVList } from '@/components/ui/kv-list'
import { Sheet, SheetContent } from '@/components/ui/sheet'
import { AlertCard, sortAlerts } from '@/features/weather/AlertCard'
import { formatDateTimeIn } from '@/features/weather/format'
import { useLocations } from '@/features/weather/hooks'
import { LocationSelect } from '@/features/weather/LocationSelect'
import { AlertStatusBadge, SeverityBadge, severityRank } from '@/features/weather/status'
import { activeAlertsQuery, alertQuery, alertsQuery } from '@/lib/api/queries'
import type { Alert, AlertSeverity } from '@/lib/api/types'
import { locationNames } from './parts'

const SEVERITY_FILTER: { value: '' | AlertSeverity; label: string }[] = [
  { value: '', label: 'Any severity' },
  { value: 'moderate', label: 'Moderate or worse' },
  { value: 'severe', label: 'Severe or worse' },
  { value: 'extreme', label: 'Extreme' },
]

const atLeast = (a: AlertSeverity, min: '' | AlertSeverity) => !min || severityRank(a) <= severityRank(min)
const covers = (a: Alert, slug: string) => !slug || (a.locations ?? []).some((l) => l.location === slug)

function Filters({ location, onLocation, severity, onSeverity }: { location: string; onLocation: (s: string) => void; severity: '' | AlertSeverity; onSeverity: (s: '' | AlertSeverity) => void }) {
  const { data: locations } = useLocations()
  return (
    <div className="flex flex-wrap items-end gap-3">
      <Field label="Location" className="w-full sm:w-52">
        {(p) => <LocationSelect {...p} locations={locations} value={location} onChange={onLocation} allLabel="All locations" />}
      </Field>
      <Field label="Severity" className="w-full sm:w-48">
        {(p) => (
          <NativeSelect {...p} value={severity} onChange={(e) => onSeverity(e.target.value as '' | AlertSeverity)}>
            {SEVERITY_FILTER.map((s) => (
              <option key={s.value} value={s.value}>
                {s.label}
              </option>
            ))}
          </NativeSelect>
        )}
      </Field>
    </div>
  )
}

/** ActiveAlertsPanel shows the official warnings in force or about to be, as issued. */
export function ActiveAlertsPanel({ location, onLocation }: { location: string; onLocation: (s: string) => void }) {
  const alerts = useQuery(activeAlertsQuery)
  const { data: locations } = useLocations()
  const [severity, setSeverity] = React.useState<'' | AlertSeverity>('')
  const names = locationNames(locations)
  const list = sortAlerts((alerts.data ?? []).filter((a) => covers(a, location) && atLeast(a.severity, severity)))
  const active = list.filter((a) => a.status === 'active').length
  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-prose text-[13px] leading-5 text-muted">
        Official warnings from the national weather services, through MeteoAlarm. Their text is shown exactly as issued, with the issuer and the time of issue.
      </p>
      <Filters location={location} onLocation={onLocation} severity={severity} onSeverity={setSeverity} />
      {alerts.isPending && <Skeleton className="h-32" />}
      {alerts.isError && <ErrorState title="The warnings could not be loaded" error={alerts.error} onRetry={() => void alerts.refetch()} />}
      {alerts.data && list.length === 0 && (
        <EmptyState
          icon={ShieldCheck}
          title={alerts.data.length ? 'No warning matches these filters.' : 'No official warnings are in force.'}
          description="Warnings appear here as soon as the issuing service publishes them for one of your locations."
        />
      )}
      {list.length > 0 && (
        <>
          <p className="text-meta font-normal text-secondary" role="status">
            {active} in effect{list.length > active ? `, ${list.length - active} upcoming` : ''}
          </p>
          <div className="grid gap-3 lg:grid-cols-2">
            {list.map((a) => (
              <AlertCard key={a.id} alert={a} locationNames={names} compact />
            ))}
          </div>
        </>
      )}
    </div>
  )
}

/** AlertHistoryPanel lists warnings of the past too: ended, cancelled, superseded, and those the feed stopped carrying. */
export function AlertHistoryPanel({ location, onLocation, selected, onSelect }: { location: string; onLocation: (s: string) => void; selected?: string; onSelect: (id: string | undefined) => void }) {
  const alerts = useQuery(alertsQuery({ limit: 500, location: location || undefined }))
  const { data: locations, prefs } = useLocations()
  const [severity, setSeverity] = React.useState<'' | AlertSeverity>('')
  const names = locationNames(locations)
  const tz = prefs?.timezone
  const rows = (alerts.data ?? []).filter((a) => atLeast(a.severity, severity)).sort((a, b) => Date.parse(b.sent) - Date.parse(a.sent))
  const columns: Column<Alert>[] = [
    {
      id: 'warning',
      header: 'Warning',
      grow: true,
      cell: (a) => (
        <button type="button" onClick={() => onSelect(a.id)} className="block max-w-full truncate text-left text-primary hover:underline md:line-clamp-2 md:whitespace-normal">
          {a.headline || a.event}
        </button>
      ),
    },
    { id: 'severity', header: 'Severity', width: '7.5rem', cell: (a) => <SeverityBadge severity={a.severity} /> },
    { id: 'status', header: 'Status', width: '9rem', cell: (a) => <AlertStatusBadge status={a.status} /> },
    { id: 'valid', header: 'Valid', width: '15rem', from: 'lg', className: 'md:min-w-44 md:whitespace-normal', cell: (a) => <span className="tabular">{`${formatDateTimeIn(a.onset ?? a.effective ?? a.sent, tz, prefs)} – ${a.expires ? formatDateTimeIn(a.expires, tz, prefs) : '…'}`}</span> },
    { id: 'locations', header: 'Locations', from: 'md', width: '12rem', className: 'md:whitespace-normal', cell: (a) => <span className="md:line-clamp-2">{(a.locations ?? []).map((l) => names[l.location] ?? l.location).join(', ') || '—'}</span> },
    { id: 'issuer', header: 'Issued by', from: 'xl', width: '8rem', cell: (a) => a.sender || a.authority },
    { id: 'sent', header: 'Issued', width: '9rem', from: 'sm', cell: (a) => <span className="tabular">{formatDateTimeIn(a.sent, tz, prefs)}</span> },
  ]
  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-prose text-[13px] leading-5 text-muted">
        Every warning Cirrus has seen, newest first. <strong className="font-medium text-secondary">No longer in feed</strong> means MeteoAlarm stopped carrying it; only the issuer can
        cancel a warning, and that shows as <strong className="font-medium text-secondary">Cancelled</strong>.
      </p>
      <Filters location={location} onLocation={onLocation} severity={severity} onSeverity={setSeverity} />
      {alerts.isError ? (
        <ErrorState title="The warnings could not be loaded" error={alerts.error} onRetry={() => void alerts.refetch()} />
      ) : (
        <DataTable
          label="Warnings"
          columns={columns}
          rows={alerts.data ? rows : undefined}
          rowId={(a) => a.id}
          onRowClick={(a) => onSelect(a.id)}
          selectedId={selected}
          empty={<EmptyState icon={TriangleAlert} title="No warnings yet." description="Warnings for your locations are kept here after they end." />}
        />
      )}
      <AlertSheet id={selected} names={names} onClose={() => onSelect(undefined)} />
    </div>
  )
}

const HISTORY_LABELS: Record<string, string> = { withdrawn: 'No longer in feed', active: 'In effect' }

function AlertSheet({ id, names, onClose }: { id?: string; names: Record<string, string>; onClose: () => void }) {
  const q = useQuery({ ...alertQuery(id ?? ''), enabled: !!id })
  const { prefs } = useLocations()
  return (
    <Sheet open={!!id} onOpenChange={(o) => !o && onClose()}>
      <SheetContent title={q.data?.alert.headline || q.data?.alert.event || 'Warning'} description="As issued, with every change Cirrus saw." width={560}>
        {q.isPending && <Skeleton className="h-48" />}
        {q.isError && <ErrorState title="The warning could not be loaded" error={q.error} onRetry={() => void q.refetch()} />}
        {q.data && (
          <div className="flex flex-col gap-5">
            <AlertCard alert={q.data.alert} locationNames={names} />
            <section aria-labelledby="alert-history">
              <h3 id="alert-history" className="mb-2 text-section text-primary">
                History
              </h3>
              {(q.data.history ?? []).length === 0 ? (
                <p className="text-meta font-normal text-muted">No changes since it was first seen.</p>
              ) : (
                <ol className="flex flex-col gap-2 border-l border-subtle pl-3">
                  {(q.data.history ?? []).map((h, i) => (
                    <li key={i} className="text-[13px] leading-5">
                      <span className="text-meta font-normal text-muted tabular">{formatDateTimeIn(h.at, prefs?.timezone, prefs)}</span>
                      <p className="text-secondary">
                        {h.from ? `${HISTORY_LABELS[h.from] ?? h.from} → ` : ''}
                        <span className="text-primary">{HISTORY_LABELS[h.to] ?? h.to}</span>
                        {h.note && <span className="text-muted"> · {h.note}</span>}
                      </p>
                    </li>
                  ))}
                </ol>
              )}
            </section>
            <section aria-labelledby="alert-ids">
              <h3 id="alert-ids" className="mb-2 text-section text-primary">
                Identifiers
              </h3>
              <KVList
                labelWidth="8rem"
                items={[
                  { label: 'CAP identifier', value: q.data.alert.identifier, mono: true },
                  { label: 'Thread', value: q.data.alert.thread_id, mono: true },
                  { label: 'Message type', value: q.data.alert.msg_type },
                  { label: 'First seen', value: formatDateTimeIn(q.data.alert.first_seen_at, prefs?.timezone, prefs) },
                  { label: 'Last seen', value: formatDateTimeIn(q.data.alert.last_seen_at, prefs?.timezone, prefs) },
                  q.data.alert.missing_since && { label: 'Missing from feed since', value: formatDateTimeIn(q.data.alert.missing_since, prefs?.timezone, prefs) },
                  { label: 'Certainty', value: q.data.alert.certainty || '—' },
                  { label: 'Urgency', value: q.data.alert.urgency || '—' },
                ]}
              />
            </section>
          </div>
        )}
      </SheetContent>
    </Sheet>
  )
}
