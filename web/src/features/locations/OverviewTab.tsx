import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Card } from '@/components/ui/card'
import { ErrorState, Skeleton } from '@/components/ui/feedback'
import { RelativeTime } from '@/components/ui/time'
import { airQuery, alertsQuery, currentQuery, forecastQuery, publishedEventsQuery, sunQuery } from '@/lib/api/queries'
import type { Location } from '@/lib/api/types'
import { useCan } from '@/lib/session'
import { AlertCard, sortAlerts } from '@/features/weather/AlertCard'
import { localDate } from '@/features/weather/format'
import { usePrefs } from '@/features/weather/hooks'
import { CurrentPanel } from '@/features/forecast/CurrentPanel'
import { HourlyForecast } from '@/features/forecast/HourlyForecast'
import { NearbyCard } from './NearbyCard'

/** OverviewTab is a location at a glance: now, the next two days, warnings in force and what changed lately. */
export function OverviewTab({ location }: { location: Location }) {
  const prefs = usePrefs()
  const id = location.id
  const current = useQuery(currentQuery(id))
  const forecast = useQuery(forecastQuery(id, { hours: 48, days: 2 }))
  const sun = useQuery(sunQuery(id, 3))
  const air = useQuery({ ...airQuery(id, 1), retry: false })
  const warnings = useQuery(alertsQuery({ location: location.slug, in_force: true }))
  const canEvents = useCan('publishing:read')
  const events = useQuery({ ...publishedEventsQuery(location.slug), enabled: canEvents })
  const today = localDate(new Date(), location.timezone)
  const sunToday = sun.data?.find((s) => s.date === today)

  return (
    <div className="flex flex-col gap-4">
      {(warnings.data?.length ?? 0) > 0 && (
        <section aria-labelledby="loc-warnings" className="flex flex-col gap-2">
          <h2 id="loc-warnings" className="text-section text-primary">
            Warnings in force
          </h2>
          {sortAlerts(warnings.data!).map((a) => (
            <AlertCard key={a.id} alert={a} compact />
          ))}
        </section>
      )}
      <Card className="p-4">
        <h2 className="mb-3 text-section text-primary">Now</h2>
        {current.isPending ? (
          <Skeleton className="h-40" />
        ) : current.isError ? (
          <ErrorState title="The current conditions could not be loaded" error={current.error} onRetry={() => void current.refetch()} />
        ) : (
          <CurrentPanel current={current.data} timeZone={location.timezone} prefs={prefs} today={forecast.data?.daily?.find((d) => d.date === today)} sun={sunToday} air={air.data} />
        )}
      </Card>
      <Card className="p-4">
        <div className="mb-3 flex items-baseline justify-between gap-2">
          <h2 className="text-section text-primary">Next 48 hours</h2>
          <Link to="/locations/$id" params={{ id: location.slug }} search={{ tab: 'forecast' }} className="text-meta text-accent-fg hover:underline">
            Full forecast
          </Link>
        </div>
        {forecast.isPending ? (
          <Skeleton className="h-48" />
        ) : forecast.isError ? (
          <ErrorState title="The forecast could not be loaded" error={forecast.error} onRetry={() => void forecast.refetch()} />
        ) : (
          <HourlyForecast forecast={forecast.data} timeZone={location.timezone} prefs={prefs} sun={sun.data} hours={48} />
        )}
      </Card>
      <NearbyCard location={location} />
      {canEvents && (
        <Card className="p-4">
          <h2 className="mb-2 text-section text-primary">Recent changes</h2>
          {events.isPending ? (
            <Skeleton className="h-16" />
          ) : events.isError ? (
            <ErrorState title="The events could not be loaded" error={events.error} />
          ) : events.data.length === 0 ? (
            <p className="text-[13px] text-muted">No events about this location yet.</p>
          ) : (
            <ul className="flex flex-col divide-y divide-subtle text-[13px]">
              {events.data.slice(0, 8).map((e) => (
                <li key={e.id} className="flex items-baseline justify-between gap-3 py-1.5">
                  <span className="min-w-0 truncate text-primary" title={e.type}>
                    {e.summary}
                  </span>
                  <RelativeTime value={e.created_at} className="shrink-0 text-meta font-normal text-muted" />
                </li>
              ))}
            </ul>
          )}
        </Card>
      )}
    </div>
  )
}
