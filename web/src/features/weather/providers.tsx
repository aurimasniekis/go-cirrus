import { useQuery } from '@tanstack/react-query'
import { Info } from 'lucide-react'
import { SERIES_COLORS, type ChartColor } from '@/components/charts/colors'
import { providersQuery } from '@/lib/api/queries'
import type { Provider, Source } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { formatDistance } from './format'

/**
 * Providers keep one colour everywhere: their position in the list of
 * providers picks the categorical slot, so hiding or filtering never repaints
 * the others. A ninth provider has no slot of its own and is drawn muted.
 */
export function providerColor(slug: string, providers: readonly Pick<Provider, 'slug'>[] | undefined): ChartColor {
  const i = (providers ?? []).findIndex((p) => p.slug === slug)
  return i >= 0 && i < SERIES_COLORS.length ? SERIES_COLORS[i]! : 'text-muted'
}

/** useProviders gives the provider list with its colour and name lookups. */
export function useProviders() {
  const q = useQuery(providersQuery)
  const list = q.data
  return {
    ...q,
    color: (slug: string) => providerColor(slug, list),
    name: (slug: string) => list?.find((p) => p.slug === slug)?.name ?? slug,
  }
}

/** sourceName names a source with its station: "Meteo.lt · Vilnius (3.2 km)". */
export function sourceName(s: Pick<Source, 'provider' | 'provider_name' | 'station_name' | 'station' | 'distance_m'>): string {
  const station = s.station_name || s.station
  return [s.provider_name || s.provider, station && (s.distance_m ? `${station} (${formatDistance(s.distance_m)})` : station)].filter(Boolean).join(' · ')
}

/**
 * Attribution lists the credit lines the providers' licences require, for
 * every source whose data is shown. Every panel or chart of provider data
 * ends with one.
 */
export function Attribution({ sources, attributions, className }: { sources?: readonly Pick<Source, 'attribution' | 'used'>[] | null; attributions?: (string | undefined)[]; className?: string }) {
  const lines = [...new Set([...(sources ?? []).filter((s) => s.used !== false).map((s) => s.attribution), ...(attributions ?? [])].filter((a): a is string => !!a))]
  if (lines.length === 0) return null
  return (
    <footer className={cn('flex items-start gap-1.5 text-micro font-normal text-muted', className)}>
      <Info className="mt-px size-3 shrink-0" strokeWidth={1.75} aria-hidden="true" />
      <p>
        <span className="sr-only">Data sources: </span>
        {lines.map((l, i) => (
          <span key={l}>
            {i > 0 && <span aria-hidden="true"> · </span>}
            {l}
          </span>
        ))}
      </p>
    </footer>
  )
}
