import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { History } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { DataTable, type Column } from '@/components/ui/data-table'
import { EmptyState, ErrorState } from '@/components/ui/feedback'
import { RelativeTime } from '@/components/ui/time'
import { LocationSelect } from '@/features/weather/LocationSelect'
import { locationsQuery, publishedEventsQuery } from '@/lib/api/queries'
import type { PublishedEvent } from '@/lib/api/types'
import { eventName } from './helpers'

/** PublishedEventsPanel is the log of the latest events Cirrus published, to Pulse and to webhooks. */
export function PublishedEventsPanel() {
  const [location, setLocation] = React.useState<string>()
  const q = useQuery(publishedEventsQuery(location))
  const locations = useQuery(locationsQuery())
  const bySlug = new Map((locations.data ?? []).map((l) => [l.slug, l]))
  const columns: Column<PublishedEvent>[] = [
    { id: 'time', header: 'Time', width: '7.5rem', cell: (e) => <RelativeTime value={e.created_at} className="text-meta font-normal tabular text-muted" /> },
    { id: 'type', header: 'Event', width: '14rem', cell: (e) => <span className="truncate font-mono text-[12px] text-primary md:block md:max-w-40 xl:max-w-none" title={eventName(e.type)}>{eventName(e.type)}</span> },
    {
      id: 'summary',
      header: 'Summary',
      grow: true,
      cell: (e) => (
        <div className="min-w-0 py-1">
          <span className="block truncate text-primary" title={e.summary}>{e.summary || '—'}</span>
          <span className="block truncate font-mono text-micro font-normal text-muted" title={e.subject}>{e.subject}</span>
        </div>
      ),
    },
    {
      id: 'location',
      header: 'Location',
      width: '10rem',
      from: 'md',
      cell: (e) => {
        if (!e.location) return <span className="text-muted">—</span>
        const l = bySlug.get(e.location)
        return l ? (
          <Link to="/locations/$id" params={{ id: l.slug }} title={l.name} className="truncate text-secondary hover:text-primary hover:underline md:block md:max-w-32 xl:max-w-40">
            {l.name}
          </Link>
        ) : (
          <span className="truncate text-muted md:block md:max-w-32 xl:max-w-40" title={e.location}>{e.location}</span>
        )
      },
    },
    { id: 'pulse', header: 'Pulse', width: '6rem', from: 'sm', cell: (e) => (e.pulse === 'queued' ? <Badge tone="accent">Queued</Badge> : <Badge>Skipped</Badge>) },
    { id: 'webhooks', header: 'Webhooks', width: '6rem', align: 'right', from: 'sm', cell: (e) => <span className="font-mono text-[12px] tabular">{e.webhooks}</span> },
  ]
  if (q.isError) return <ErrorState title="The published events could not be loaded" error={q.error} onRetry={() => void q.refetch()} />
  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-end justify-between gap-3">
        <p className="max-w-prose text-[13px] leading-5 text-muted">
          The latest 100 events, newest first. Pulse shows Skipped while Pulse is off or not configured; Webhooks counts the deliveries queued.
        </p>
        <LocationSelect aria-label="Location" locations={locations.data} value={location ?? ''} onChange={(v) => setLocation(v || undefined)} allLabel="All locations" className="w-52" />
      </div>
      <DataTable
        label="Published events"
        columns={columns}
        rows={q.data}
        rowId={(e) => e.id}
        rowHeight={44}
        empty={<EmptyState icon={History} title="Nothing published yet" description="Events appear here when the weather changes, a forecast or warning arrives, or a rule triggers or clears." />}
      />
    </div>
  )
}
