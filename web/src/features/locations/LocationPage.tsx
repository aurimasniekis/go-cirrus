import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { MapPin, Pencil, RefreshCw } from 'lucide-react'
import { PageContainer, PageHeader } from '@/components/shell/PageHeader'
import { Button } from '@/components/ui/button'
import { Chip, tintFor } from '@/components/ui/chip'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ApiError } from '@/lib/api/client'
import { locationQuery } from '@/lib/api/queries'
import type { Location } from '@/lib/api/types'
import { useCan } from '@/lib/session'
import { usePrefs } from '@/features/weather/hooks'
import { HistoryExplorer } from '@/features/history/HistoryExplorer'
import { LocationRules } from '@/features/rules/LocationRules'
import { LocalTime } from '@/features/forecast/CurrentPanel'
import { ForecastTab } from './ForecastTab'
import { formatCoords, privacyLabel, useCollectNow } from './model'
import { OverviewTab } from './OverviewTab'
import { SettingsTab } from './SettingsTab'
import { SourcesTab } from './SourcesTab'

export const LOCATION_TABS = ['overview', 'forecast', 'sources', 'history', 'rules', 'settings'] as const
export type LocationTab = (typeof LOCATION_TABS)[number]

const TAB_LABELS: Record<LocationTab, string> = { overview: 'Overview', forecast: 'Forecast', sources: 'Sources', history: 'History', rules: 'Rules', settings: 'Settings' }

/** LocationPage is one location: its header and the tabs about it; `tab` lives in the URL. */
export function LocationPage({ id, tab, onTab }: { id: string; tab: LocationTab; onTab: (t: LocationTab) => void }) {
  const q = useQuery(locationQuery(id))
  if (q.isPending)
    return (
      <PageContainer wide>
        <Skeleton className="mt-6 h-10 w-64 md:mt-9" />
        <Skeleton className="mt-6 h-64" />
      </PageContainer>
    )
  if (q.isError) {
    const missing = q.error instanceof ApiError && q.error.status === 404
    return (
      <PageContainer wide>
        <PageHeader title="Location" icon={MapPin} back={{ to: '/locations', label: 'Locations' }} />
        {missing ? (
          <EmptyState
            icon={MapPin}
            title="No such location"
            description="It may have been removed or renamed."
            action={
              <Button asChild>
                <Link to="/locations">All locations</Link>
              </Button>
            }
          />
        ) : (
          <ErrorState title="The location could not be loaded" error={q.error} onRetry={() => void q.refetch()} />
        )}
      </PageContainer>
    )
  }
  const l = q.data.data
  return (
    <PageContainer wide>
      <Header location={l} onEdit={() => onTab('settings')} />
      <Tabs value={tab} onValueChange={(v) => onTab(v as LocationTab)}>
        <TabsList aria-label="Location">
          {LOCATION_TABS.map((t) => (
            <TabsTrigger key={t} value={t}>
              {TAB_LABELS[t]}
            </TabsTrigger>
          ))}
        </TabsList>
        <TabsContent value="overview">
          <OverviewTab location={l} />
        </TabsContent>
        <TabsContent value="forecast">
          <ForecastTab location={l} />
        </TabsContent>
        <TabsContent value="sources">
          <SourcesTab location={l} etag={q.data.etag} />
        </TabsContent>
        <TabsContent value="history">
          <HistoryExplorer location={l.slug} embedded />
        </TabsContent>
        <TabsContent value="rules">
          <LocationRules location={l.slug} />
        </TabsContent>
        <TabsContent value="settings">
          <SettingsTab location={l} etag={q.data.etag} />
        </TabsContent>
      </Tabs>
    </PageContainer>
  )
}

function Header({ location: l, onEdit }: { location: Location; onEdit: () => void }) {
  const can = useCan('locations:manage')
  const prefs = usePrefs()
  const collect = useCollectNow()
  const place = [l.admin, l.country].filter(Boolean).join(', ')
  return (
    <PageHeader
      title={l.name}
      icon={MapPin}
      back={{ to: '/locations', label: 'Locations' }}
      description={
        <span className="flex flex-col gap-1.5">
          <span className="flex flex-wrap items-center gap-x-2 gap-y-0.5">
            {place && <span>{place}</span>}
            {place && <span aria-hidden="true">·</span>}
            <LocalTime timeZone={l.timezone} prefs={prefs} className="tabular" />
            <span className="text-muted">({l.timezone.replaceAll('_', ' ')})</span>
          </span>
          <span className="flex flex-wrap items-center gap-x-2 gap-y-1 text-meta font-normal text-muted">
            <Coordinates location={l} />
            {l.elevation !== undefined && <span className="tabular">· {Math.round(l.elevation)} m</span>}
            {!l.collect && <Chip tone="warning">Collection paused</Chip>}
            {(l.tags ?? []).map((t) => (
              <Chip key={t} tone={tintFor(t)}>
                {t}
              </Chip>
            ))}
          </span>
        </span>
      }
      actions={
        can && (
          <>
            <Button onClick={() => collect.mutate(l.slug)} disabled={!l.collect || collect.isPending} title={l.collect ? 'Collect every source of this location now' : 'Collection is paused'}>
              <RefreshCw aria-hidden="true" className={collect.isPending ? 'animate-spin' : undefined} /> Collect now
            </Button>
            <Button variant="ghost" onClick={onEdit}>
              <Pencil aria-hidden="true" /> Edit
            </Button>
          </>
        )
      }
    />
  )
}

/**
 * Coordinates shows the position as precisely as its privacy allows for the
 * reader: managers see it exactly, with the privacy beside it.
 */
function Coordinates({ location: l }: { location: Location }) {
  const manager = useCan('locations:manage')
  if (l.privacy === 'private' && !manager) return <span>Coordinates private</span>
  const digits = l.privacy === 'approximate' && !manager ? 2 : 4
  return (
    <span className="tabular">
      {formatCoords(l, digits)}
      {l.privacy !== 'exact' && <span className="ml-1">({privacyLabel(l.privacy).toLowerCase()} outside management)</span>}
    </span>
  )
}
