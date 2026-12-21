import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Columns3, House, MapPin, Plus, Square } from 'lucide-react'
import { PageContainer, PageHeader } from '@/components/shell/PageHeader'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { Segmented } from '@/components/ui/segmented'
import { activeAlertsQuery, airQuery, currentQuery, forecastQuery, sunQuery } from '@/lib/api/queries'
import type { Forecast, Location } from '@/lib/api/types'
import { useCan } from '@/lib/session'
import { setHomeView, useUI, type HomeView } from '@/lib/ui-store'
import { cn } from '@/lib/utils'
import { AlertCard, sortAlerts } from '@/features/weather/AlertCard'
import { ConditionIcon, conditionLabel, currentIsDay } from '@/features/weather/conditions'
import { METRIC_ICONS, WeatherIcon } from '@/features/weather/icons'
import { formatTemp, formatValue, isValue, localDate, MISSING } from '@/features/weather/format'
import { useLocations } from '@/features/weather/hooks'
import { LocationSelect } from '@/features/weather/LocationSelect'
import { CurrentPanel, LocalTime } from '@/features/forecast/CurrentPanel'
import { DailyForecast } from '@/features/forecast/DailyForecast'
import { HourlyForecast } from '@/features/forecast/HourlyForecast'
import { CollectionHealth } from '@/features/locations/LocationsList'
import { useLocationStatus } from '@/features/locations/model'
import { NearbyCard } from '@/features/locations/NearbyCard'
import { OpsHealth } from './OpsHealth'
import { homeSelection } from './side'
import { SideBySide } from './SideBySide'

/**
 * HomePage is the weather at a glance: the chosen location now, its next two
 * days and ten days, warnings in force, the other locations, and a quiet line
 * on whether collection is healthy.
 */
export function HomePage({ location, onLocation }: { location?: string; onLocation: (slug: string | undefined) => void }) {
  const locations = useLocations()
  const canAdd = useCan('locations:manage')
  const alerts = useQuery(activeAlertsQuery)
  const view = useUI((s) => s.homeView)
  const picked = useUI((s) => s.homeLocations)

  if (locations.isPending)
    return (
      <PageContainer>
        <PageHeader title="Home" icon={House} />
        <Skeleton className="h-56" />
      </PageContainer>
    )
  if (locations.isError)
    return (
      <PageContainer>
        <PageHeader title="Home" icon={House} />
        <ErrorState title="The locations could not be loaded" error={locations.error} onRetry={() => void locations.refetch()} />
      </PageContainer>
    )
  if (locations.data!.length === 0)
    return (
      <PageContainer>
        <PageHeader title="Home" icon={House} />
        <EmptyState
          icon={MapPin}
          title="No locations yet"
          description={canAdd ? 'Add a place, and Cirrus starts collecting its weather from the providers you have set up.' : 'An operator has to add a location before there is weather to show.'}
          action={
            canAdd && (
              <Button variant="primary" asChild>
                <Link to="/locations" search={{ add: true }}>
                  <Plus aria-hidden="true" /> Add location
                </Link>
              </Button>
            )
          }
        />
      </PageContainer>
    )

  const list = locations.data!
  const chosen = list.find((l) => l.slug === location) ?? locations.primary!
  const names = Object.fromEntries(list.map((l) => [l.slug, l.name]))
  const warnings = sortAlerts(alerts.data ?? [])
  const side = view === 'side' && list.length > 1
  const viewSwitch = list.length > 1 && (
    <Segmented<HomeView>
      label="Layout"
      size="sm"
      value={side ? 'side' : 'single'}
      onValueChange={setHomeView}
      options={[
        { value: 'single', label: 'One location', icon: <Square aria-hidden="true" />, iconOnly: true },
        { value: 'side', label: 'Side by side', icon: <Columns3 aria-hidden="true" />, iconOnly: true },
      ]}
    />
  )

  if (side) {
    const shown = homeSelection(list, picked)
    const here = warnings.filter((a) => (a.locations ?? []).some((x) => shown.some((l) => l.slug === x.location)))
    return (
      <PageContainer>
        <PageHeader title="Home" icon={House} description={`${shown.length} of ${list.length} locations side by side`} actions={viewSwitch} />
        <div className="flex flex-col gap-4 pb-8">
          {here.length > 0 && (
            <section aria-labelledby="home-warnings" className="flex flex-col gap-2">
              <h2 id="home-warnings" className="text-section text-primary">
                Warnings in force
              </h2>
              {here.map((a) => (
                <AlertCard key={a.id} alert={a} locationNames={names} compact />
              ))}
            </section>
          )}
          <SideBySide all={list} shown={shown} prefs={locations.prefs} warnings={warnings} />
          <OpsHealth />
        </div>
      </PageContainer>
    )
  }
  const mine = warnings.filter((a) => (a.locations ?? []).some((x) => x.location === chosen.slug))
  const others = warnings.filter((a) => !mine.includes(a))

  return (
    <PageContainer>
      <PageHeader
        title={chosen.name}
        icon={House}
        description={
          <span className="flex flex-wrap items-center gap-x-2">
            {[chosen.admin, chosen.country].filter(Boolean).join(', ') && <span>{[chosen.admin, chosen.country].filter(Boolean).join(', ')} ·</span>}
            <LocalTime timeZone={chosen.timezone} prefs={locations.prefs} className="tabular" />
          </span>
        }
        actions={
          list.length > 1 && (
            <div className="flex items-center gap-2">
              <LocationSelect
                aria-label="Location"
                className="w-44"
                locations={list}
                value={chosen.slug}
                onChange={(slug) => onLocation(slug === locations.primary?.slug ? undefined : slug)}
              />
              {viewSwitch}
            </div>
          )
        }
      />
      <div className="flex flex-col gap-4 pb-8">
        {(mine.length > 0 || others.length > 0) && (
          <section aria-labelledby="home-warnings" className="flex flex-col gap-2">
            <h2 id="home-warnings" className="text-section text-primary">
              Warnings in force
            </h2>
            {mine.map((a) => (
              <AlertCard key={a.id} alert={a} locationNames={names} compact />
            ))}
            {others.map((a) => (
              <AlertCard key={a.id} alert={a} locationNames={names} compact />
            ))}
          </section>
        )}
        <Primary location={chosen} />
        <NearbyCard location={chosen} compact />
        {list.length > 1 && <OtherLocations locations={list.filter((l) => l.id !== chosen.id)} onPick={onLocation} />}
        <OpsHealth />
      </div>
    </PageContainer>
  )
}

function Primary({ location: l }: { location: Location }) {
  const { prefs } = useLocations()
  const current = useQuery(currentQuery(l.id))
  const forecast = useQuery(forecastQuery(l.id, { hours: 240, days: 10 }))
  const sun = useQuery(sunQuery(l.id, 10))
  const air = useQuery({ ...airQuery(l.id, 1), retry: false })
  const today = localDate(new Date(), l.timezone)
  return (
    <>
      <Card className="p-4">
        <h2 className="sr-only">Now</h2>
        {current.isPending ? (
          <Skeleton className="h-44" />
        ) : current.isError ? (
          <ErrorState title="The current conditions could not be loaded" error={current.error} onRetry={() => void current.refetch()} />
        ) : (
          <CurrentPanel current={current.data} timeZone={l.timezone} prefs={prefs} today={forecast.data?.daily?.find((d) => d.date === today)} sun={sun.data?.find((s) => s.date === today)} air={air.data} />
        )}
      </Card>
      <Card className="p-4">
        <div className="mb-3 flex items-baseline justify-between gap-2">
          <h2 className="text-section text-primary">Next 48 hours</h2>
          {forecast.data && <ForecastSource forecast={forecast.data} />}
        </div>
        {forecast.isPending ? (
          <Skeleton className="h-56" />
        ) : forecast.isError ? (
          <ErrorState title="The forecast could not be loaded" error={forecast.error} onRetry={() => void forecast.refetch()} />
        ) : (
          <HourlyForecast forecast={forecast.data} timeZone={l.timezone} prefs={prefs} sun={sun.data} hours={48} syncKey={`home-${l.id}`} />
        )}
      </Card>
      <Card className="p-4">
        <div className="mb-2 flex items-baseline justify-between gap-2">
          <h2 className="text-section text-primary">Next days</h2>
          <Link to="/locations/$id" params={{ id: l.slug }} search={{ tab: 'forecast' }} className="text-meta text-accent-fg hover:underline">
            Compare forecasts
          </Link>
        </div>
        {forecast.isPending ? <Skeleton className="h-56" /> : forecast.data ? <DailyForecast forecast={forecast.data} timeZone={l.timezone} prefs={prefs} sun={sun.data} /> : null}
      </Card>
    </>
  )
}

/** ForecastSource names the forecast answering, and says when it is a fallback. */
function ForecastSource({ forecast }: { forecast: Forecast }) {
  const s = forecast.source
  return (
    <span className="truncate text-meta font-normal text-muted">
      {s.provider_name || s.provider}
      {forecast.model && ` · ${forecast.model}`}
      {forecast.fallback && <span className="text-warning-fg"> · fallback</span>}
    </span>
  )
}

/** OtherLocations is one compact row per other location, each a link to it. */
function OtherLocations({ locations, onPick }: { locations: Location[]; onPick: (slug: string) => void }) {
  const status = useLocationStatus()
  return (
    <Card className="overflow-hidden">
      <div className="flex items-baseline justify-between gap-2 px-4 pt-3 pb-2">
        <h2 className="text-section text-primary">Other locations</h2>
        <Link to="/locations" className="text-meta text-accent-fg hover:underline">
          All locations
        </Link>
      </div>
      <ul className="divide-y divide-subtle border-t border-subtle">
        {locations.map((l) => (
          <OtherRow key={l.id} location={l} status={status(l)} onPick={() => onPick(l.slug)} />
        ))}
      </ul>
    </Card>
  )
}

function OtherRow({ location: l, status, onPick }: { location: Location; status: ReturnType<ReturnType<typeof useLocationStatus>>; onPick: () => void }) {
  const current = useQuery(currentQuery(l.id))
  const forecast = useQuery(forecastQuery(l.id, { hours: 24, days: 1 }))
  const today = forecast.data?.daily?.find((d) => d.date === localDate(new Date(), l.timezone))
  const t = current.data?.values?.temperature
  const prob = today?.values.precipitation_probability_max
  return (
    <li className="flex items-center gap-3 px-4 py-2 text-[13px]">
      <ConditionIcon condition={current.data?.condition} isDay={currentIsDay(current.data)} className="size-5 shrink-0" />
      <span className="min-w-0 flex-1">
        <Link to="/locations/$id" params={{ id: l.slug }} className="block truncate font-medium text-primary hover:text-accent-fg">
          {l.name}
        </Link>
        <span className="block truncate text-meta font-normal text-muted">{current.data ? current.data.condition_text || conditionLabel(current.data.condition) : MISSING}</span>
      </span>
      <span className="w-12 text-right text-[15px] font-medium text-primary tabular">{t ? formatValue(t.value, t.unit, { decimals: 0 }) : MISSING}</span>
      <span className="hidden w-16 text-right text-secondary tabular sm:inline" title="Today's low and high">
        {formatTemp(today?.values.temperature_min)}/{formatTemp(today?.values.temperature_max)}
      </span>
      <span className={cn('hidden w-12 items-center justify-end gap-0.5 tabular sm:inline-flex', isValue(prob) && prob >= 50 ? 'text-chart-precip' : 'text-muted')} title="Highest rain probability today">
        <WeatherIcon name={METRIC_ICONS.precipitation_probability} className="size-4" />
        <span className="sr-only">Rain probability</span>
        {formatValue(prob, '%')}
      </span>
      <span className="w-20 text-right text-meta">
        {status.warnings.length > 0 ? (
          <span className="text-warning-fg">
            {status.warnings.length} {status.warnings.length === 1 ? 'warning' : 'warnings'}
          </span>
        ) : (
          <CollectionHealth location={l} status={status} />
        )}
      </span>
      <Button size="sm" variant="ghost" className="hidden md:inline-flex" onClick={onPick} aria-label={`Show here: ${l.name}`}>
        Show here
      </Button>
    </li>
  )
}
