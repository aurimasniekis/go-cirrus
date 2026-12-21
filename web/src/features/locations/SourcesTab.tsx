import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { ErrorState, Skeleton } from '@/components/ui/feedback'
import { Notice } from '@/components/ui/notice'
import { currentQuery, forecastQuery, jobsQuery, providersQuery, providerTypesQuery } from '@/lib/api/queries'
import type { Job, Location } from '@/lib/api/types'
import { useCan } from '@/lib/session'
import { Backfills } from '@/features/sources/Backfills'
import { Bindings } from '@/features/sources/Bindings'
import { CapabilityMatrix } from '@/features/sources/CapabilityMatrix'
import { Inspection } from '@/features/sources/Inspection'
import { PriorityEditor } from '@/features/sources/PriorityEditor'

/**
 * SourcesTab is where a location's data comes from: what each provider can
 * give it, which are asked first, the stations and places they use, how
 * collection is going, and fetching past days.
 */
export function SourcesTab({ location, etag }: { location: Location; etag: string }) {
  const canManage = useCan('locations:manage')
  const providers = useQuery(providersQuery)
  const types = useQuery(providerTypesQuery)
  const allJobs = useQuery(jobsQuery())
  const current = useQuery(currentQuery(location.id))
  const forecast = useQuery(forecastQuery(location.id, { hours: 1, days: 1 }))
  // Jobs of this location, and the shared ones it benefits from (warnings are collected per country).
  const jobs = React.useMemo<Job[]>(
    () => (allJobs.data ?? []).filter((j) => j.location_id === location.id || (!j.location_id && j.scope === `country:${location.country}`)),
    [allJobs.data, location.id, location.country],
  )

  if (providers.isPending || types.isPending || allJobs.isPending)
    return (
      <div className="flex flex-col gap-4">
        <Skeleton className="h-64" />
        <Skeleton className="h-40" />
      </div>
    )
  const failed = providers.error ?? types.error ?? allJobs.error
  if (failed || !providers.data || !types.data)
    return (
      <ErrorState
        title="Sources could not be loaded"
        error={failed}
        onRetry={() => {
          void providers.refetch()
          void types.refetch()
          void allJobs.refetch()
        }}
      />
    )
  const ps = [...providers.data].sort((a, b) => a.name.localeCompare(b.name))

  return (
    <div className="flex flex-col gap-8">
      {!location.collect && <Notice tone="warning">This location does not collect weather. Providers answer only on demand until collection is turned on in the location&apos;s settings.</Notice>}

      <Section title="Collection" description="What each provider collects for this location, and how it is going.">
        <Inspection location={location} providers={ps} types={types.data} jobs={jobs} current={current.data} forecast={forecast.data} canManage={canManage} />
      </Section>

      <Section title="What providers offer here" description="Each provider's capabilities for this location. Hover or focus a cell for the reason.">
        <CapabilityMatrix location={location} providers={ps} types={types.data} jobs={jobs} />
      </Section>

      <Section
        title="Source priority"
        description={
          canManage
            ? 'Which providers this location asks first, per capability. Providers not listed follow in Cirrus’s ranking; if the first has nothing fresh, the next answers.'
            : 'Which providers this location asks first, per capability.'
        }
      >
        <PriorityEditor location={location} etag={etag} providers={ps} types={types.data} jobs={jobs} canManage={canManage} />
      </Section>

      <Section title="Stations, places and areas" description="Where each provider measures, forecasts and issues warnings for this location.">
        <Bindings location={location} etag={etag} providers={ps} canManage={canManage} />
      </Section>

      <Section title="History backfill" description={undefined}>
        <Backfills location={location} providers={ps} types={types.data} canManage={canManage} />
      </Section>
    </div>
  )
}

function Section({ title, description, children }: { title: string; description: React.ReactNode; children: React.ReactNode }) {
  const id = React.useId()
  return (
    <section aria-labelledby={id} className="flex flex-col gap-3">
      <div>
        <h3 id={id} className="text-section text-primary">
          {title}
        </h3>
        {description && <p className="text-meta font-normal text-muted">{description}</p>}
      </div>
      {children}
    </section>
  )
}
