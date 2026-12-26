import { createFileRoute } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { Play } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { DataTable, type Column } from '@/components/ui/data-table'
import { ErrorState, Skeleton } from '@/components/ui/feedback'
import { RelativeTime } from '@/components/ui/time'
import { Row, SectionForm, SwitchField, TextField, type Parsed } from '@/features/settings/SectionForm'
import { Meta, SettingsPage, SettingsSection } from '@/features/settings/SettingsPage'
import { Checker } from '@/features/settings/units'
import { capabilityLabel, formatLocalDate } from '@/features/weather/format'
import { usePrefs } from '@/features/weather/hooks'
import { api } from '@/lib/api/client'
import { backfillsQuery, collectionSettingsVersionedQuery, jobsQuery, locationsQuery, providersQuery } from '@/lib/api/queries'
import type { Backfill, CollectionSettings, Job } from '@/lib/api/types'
import { formatCount } from '@/lib/format'
import { useAppMutation } from '@/lib/mutation'
import { requirePermission } from '@/lib/require'
import { useCan } from '@/lib/session'

export const Route = createFileRoute('/_app/settings/collection')({ beforeLoad: requirePermission('settings:read'), component: Collection })

type NumberKey = 'concurrency' | 'max_station_km' | 'initial_backfill_days' | 'snapshot_spacing_minutes' | 'alert_missing_minutes' | 'temporary_hours'
type Values = Record<NumberKey, string> & { auto_bind_stations: boolean }

/** Limits of internal/settings Collection. */
const RULES: Record<NumberKey, { min: number; max: number }> = {
  concurrency: { min: 1, max: 32 },
  max_station_km: { min: 1, max: 500 },
  initial_backfill_days: { min: 0, max: 366 },
  snapshot_spacing_minutes: { min: 15, max: 1440 },
  alert_missing_minutes: { min: 5, max: 1440 },
  temporary_hours: { min: 1, max: 720 },
}

const KEYS = Object.keys(RULES) as NumberKey[]

const toDraft = (c: CollectionSettings): Values => ({ ...(Object.fromEntries(KEYS.map((k) => [k, String(c[k])])) as Record<NumberKey, string>), auto_bind_stations: c.auto_bind_stations })

function fromDraft(v: Values, base: CollectionSettings): Parsed<CollectionSettings> {
  const c = new Checker()
  const value: CollectionSettings = { ...base, auto_bind_stations: v.auto_bind_stations }
  for (const k of KEYS) {
    const r = RULES[k]
    value[k] = c.number(k, v[k], { whole: true, required: true, min: r.min, max: r.max, message: `A whole number from ${r.min} to ${r.max}` })
  }
  return c.ok ? { value } : { errors: c.errors }
}

function Collection() {
  const query = useQuery(collectionSettingsVersionedQuery)
  const manage = useCan('settings:manage')
  return (
    <SettingsPage title="Collection" description="How Cirrus fetches weather from providers. Each provider's own intervals and rate limits are set with the provider.">
      <SectionForm
        noun="The collection settings"
        query={query}
        queryKey={collectionSettingsVersionedQuery.queryKey}
        invalidate={[['settings', 'collection']]}
        toDraft={toDraft}
        fromDraft={fromDraft}
        put={(body, etag) => api.putVersioned('/settings/collection', { body, ifMatch: etag })}
        readOnly={!manage}
      >
        {() => (
          <>
            <SettingsSection title="Requests">
              <Row>
                <TextField name="concurrency" label="Requests at once" number="whole" hint="Requests to providers that may run at the same time. Rate limits of each provider still apply." />
              </Row>
            </SettingsSection>
            <SettingsSection title="New locations" description="What happens when a location is added.">
              <div className="flex flex-col gap-4">
                <SwitchField
                  name="auto_bind_stations"
                  label="Choose stations and places automatically"
                  hint="Binds the nearest measuring station, forecast place and warning region. You can pin others under the location's sources."
                />
                <Row>
                  <TextField name="max_station_km" label="Farthest station" unit="km" number="whole" hint="A station farther than this is not chosen automatically." />
                  <TextField
                    name="initial_backfill_days"
                    label="History fetched at once"
                    unit="days"
                    number="whole"
                    hint="Past observations fetched when a location is added, where the provider has them. 0: none."
                  />
                </Row>
                <Row>
                  <TextField
                    name="temporary_hours"
                    label="Temporary locations kept for"
                    unit="hours"
                    number="whole"
                    hint="Locations an MCP client asked about by coordinates. Their data is deleted a week later."
                  />
                </Row>
              </div>
            </SettingsSection>
            <SettingsSection title="Forecasts and warnings">
              <Row>
                <TextField
                  name="snapshot_spacing_minutes"
                  label="Forecast snapshot spacing"
                  unit="min"
                  number="whole"
                  hint="Least time between kept forecasts of a provider. A newer fetch within it replaces the latest. Forecast accuracy and forecast history are built from snapshots."
                />
                <TextField
                  name="alert_missing_minutes"
                  label="Missing warning grace"
                  unit="min"
                  number="whole"
                  hint="How long a warning may be missing from its feed before it is marked “no longer in feed”. It is never treated as cancelled: only the issuer cancels."
                />
              </Row>
            </SettingsSection>
          </>
        )}
      </SectionForm>
      <Diagnostics />
      <Backfills />
    </SettingsPage>
  )
}

/** Diagnostics are the collection jobs: one per provider, capability and scope. */
function Diagnostics() {
  const jobs = useQuery(jobsQuery())
  const locations = useQuery(locationsQuery())
  const runNow = useCan('locations:manage')
  const run = useAppMutation({
    mutationFn: (body: { provider?: string }) => api.post('/jobs/run', { body }),
    invalidate: [['jobs']],
    success: (r) => `${formatCount(r.jobs)} ${r.jobs === 1 ? 'job was' : 'jobs were'} started.`,
  })
  const name = (j: Job) => (j.location_id ? (locations.data?.find((l) => l.id === j.location_id)?.name ?? 'Removed location') : j.scope.startsWith('country:') ? `Country ${j.scope.slice(8).toUpperCase()}` : 'Provider')
  const list = jobs.data ?? []
  const failing = list.filter((j) => j.consecutive_failures > 0)
  const next = list.map((j) => j.next_run_at).filter(Boolean).sort()[0]
  const last = list.map((j) => j.last_run_at).filter(Boolean).sort().at(-1)
  const columns: Column<Job>[] = [
    {
      id: 'job',
      header: 'Job',
      grow: true,
      cell: (j) => (
        <span className="min-w-0">
          <span className="block truncate text-primary" title={capabilityLabel(j.capability)}>{capabilityLabel(j.capability)}</span>
          <span className="block truncate text-micro font-normal text-muted" title={`${j.provider} · ${name(j)}`}>
            {j.provider} · {name(j)}
          </span>
          {/* Below the width where the Error column is shown, the error is named here. */}
          {j.last_error && (
            <span className="hidden truncate text-micro font-normal text-danger-fg md:block xl:hidden" title={j.last_error}>
              {j.last_error}
            </span>
          )}
        </span>
      ),
    },
    {
      id: 'outcome',
      header: 'Outcome',
      width: '6.5rem',
      cell: (j) =>
        j.consecutive_failures > 0 ? (
          <Badge tone="danger">{j.consecutive_failures} failed</Badge>
        ) : j.last_outcome ? (
          <Badge tone={j.last_outcome === 'ok' || j.last_outcome === 'unchanged' ? 'success' : 'warning'}>{j.last_outcome}</Badge>
        ) : (
          <span className="text-muted">Not run yet</span>
        ),
    },
    ...(list.some((j) => j.last_error)
      ? [{ id: 'error', header: 'Error', from: 'xl', className: 'break-words md:min-w-40 md:whitespace-normal', cell: (j: Job) => j.last_error || <span className="text-muted">—</span> } satisfies Column<Job>]
      : []),
    { id: 'every', header: 'Every', width: '6rem', from: 'sm', className: 'tabular', cell: (j) => every(j.interval_seconds) },
    { id: 'last', header: 'Last run', width: '7rem', from: 'lg', className: 'whitespace-nowrap', cell: (j) => <RelativeTime value={j.last_run_at} /> },
    { id: 'next', header: 'Next run', width: '6.5rem', className: 'whitespace-nowrap', cell: (j) => <RelativeTime value={j.next_run_at} /> },
  ]
  const rows = [...list].sort((a, b) => b.consecutive_failures - a.consecutive_failures || (a.next_run_at ?? '').localeCompare(b.next_run_at ?? ''))
  return (
    <SettingsSection
      title="Collection jobs"
      description="Read-only: what Cirrus fetches, and how it went. Failing jobs come first."
      bare
      actions={
        runNow && (
          <Button size="sm" disabled={run.isPending} onClick={() => run.mutate({})}>
            <Play aria-hidden="true" /> Collect now
          </Button>
        )
      }
    >
      {jobs.isPending && <Skeleton className="h-32" />}
      {jobs.isError && <ErrorState title="The jobs could not be loaded" error={jobs.error} onRetry={() => void jobs.refetch()} className="py-6" />}
      {jobs.data && (
        <div className="flex flex-col gap-3">
          <Meta
            items={[
              `${formatCount(list.length)} jobs`,
              failing.length ? <span className="text-danger-fg">{failing.length} failing</span> : 'none failing',
              last && (
                <>
                  last run <RelativeTime value={last} />
                </>
              ),
              next && (
                <>
                  next <RelativeTime value={next} />
                </>
              ),
            ]}
          />
          <DataTable label="Collection jobs" columns={columns} rows={rows} rowId={(j) => j.id} virtualHeight={rows.length > 25 ? '28rem' : undefined} />
        </div>
      )}
    </SettingsSection>
  )
}

/** every writes a job's interval briefly: 3 min, 1 h, 1 d. */
function every(seconds: number): string {
  const m = Math.round(seconds / 60)
  if (m < 60) return `${m} min`
  if (m % 1440 === 0) return `${m / 1440} d`
  return m % 60 === 0 ? `${m / 60} h` : `${Math.floor(m / 60)} h ${m % 60} min`
}

const BACKFILL_TONE: Record<Backfill['status'], 'neutral' | 'accent' | 'success' | 'danger' | 'warning'> = {
  pending: 'neutral',
  running: 'accent',
  done: 'success',
  failed: 'danger',
  cancelled: 'warning',
}

/** Backfills fetch past data of a location, a day or a week at a time. */
function Backfills() {
  const q = useQuery(backfillsQuery())
  const locations = useQuery(locationsQuery({ removed: true }))
  const providers = useQuery(providersQuery)
  const manage = useCan('locations:manage')
  const prefs = usePrefs()
  const cancel = useAppMutation({
    mutationFn: (id: string) => api.post('/backfills/{id}/cancel', { path: { id } }),
    invalidate: [['backfills']],
    success: 'The backfill was stopped.',
  })
  const columns: Column<Backfill>[] = [
    {
      id: 'what',
      header: 'Backfill',
      grow: true,
      cell: (b) => {
        const place = locations.data?.find((l) => l.id === b.location_id)?.name ?? 'Removed location'
        const source = `${providers.data?.find((p) => p.id === b.provider_id)?.name ?? 'Removed provider'} · ${capabilityLabel(b.capability)}`
        return (
          <span className="min-w-0">
            <span className="block truncate text-primary" title={place}>{place}</span>
            <span className="block truncate text-micro font-normal text-muted" title={source}>{source}</span>
            {/* Below the width where the Error column is shown, the error is named here. */}
            {b.error && (
              <span className="hidden truncate text-micro font-normal text-danger-fg md:block xl:hidden" title={b.error}>
                {b.error}
              </span>
            )}
          </span>
        )
      },
    },
    {
      id: 'period',
      header: 'Period',
      width: '14.5rem',
      from: 'sm',
      // The period breaks between its dates where the table is short of room.
      className: 'tabular whitespace-nowrap md:whitespace-normal 2xl:whitespace-nowrap',
      cell: (b) => (
        <>
          <span className="whitespace-nowrap">{formatLocalDate(b.from, prefs)} –</span> <span className="whitespace-nowrap">{formatLocalDate(b.to, prefs)}</span>
        </>
      ),
    },
    {
      id: 'status',
      header: 'Status',
      width: '9.5rem',
      cell: (b) => (
        <span className="flex items-center gap-2 whitespace-nowrap md:max-xl:flex-col md:max-xl:items-start md:max-xl:gap-0.5">
          <Badge tone={BACKFILL_TONE[b.status]}>{b.status}</Badge>
          <span className="text-micro text-muted tabular">
            {b.days_done}/{b.days_total} d
          </span>
        </span>
      ),
    },
    { id: 'records', header: 'Records', width: '6rem', align: 'right', from: 'md', className: 'tabular', cell: (b) => formatCount(b.records) },
    { id: 'error', header: 'Error', from: 'xl', className: 'break-words md:min-w-40 md:whitespace-normal', cell: (b) => b.error || <span className="text-muted">—</span> },
    {
      id: 'actions',
      header: '',
      width: '5.5rem',
      align: 'right',
      cell: (b) =>
        manage &&
        (b.status === 'pending' || b.status === 'running') && (
          <Button size="sm" variant="ghost" disabled={cancel.isPending} onClick={() => cancel.mutate(b.id)}>
            Stop
          </Button>
        ),
    },
  ]
  return (
    <SettingsSection title="Backfills" description="Past observations or modeled history fetched for a location." bare>
      {q.isError ? (
        <ErrorState title="The backfills could not be loaded" error={q.error} onRetry={() => void q.refetch()} className="py-6" />
      ) : (
        <DataTable
          label="Backfills"
          columns={columns}
          rows={q.data ? [...q.data].sort((a, b) => b.created_at.localeCompare(a.created_at)) : undefined}
          rowId={(b) => b.id}
          empty={<p className="px-4 py-6 text-center text-[13px] text-muted">No backfills yet.</p>}
        />
      )}
    </SettingsSection>
  )
}
