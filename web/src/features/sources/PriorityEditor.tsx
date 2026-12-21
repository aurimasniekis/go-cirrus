import * as React from 'react'
import { ArrowDown, ArrowUp, RotateCcw, X } from 'lucide-react'
import { Button, IconButton } from '@/components/ui/button'
import { NativeSelect } from '@/components/ui/input'
import { Notice } from '@/components/ui/notice'
import { errorMessage } from '@/lib/api/client'
import type { Job, Location, Provider, ProviderType } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import { capabilityLabel } from '@/features/weather/format'
import { candidates, CAPABILITIES, offering, PRIORITY_CAPABILITIES } from './matrix'
import { isConflict, useLocationWrites } from './save'

type Order = Record<string, string[]>

const clean = (o: Record<string, string[] | null>): Order => Object.fromEntries(Object.entries(o).filter((e): e is [string, string[]] => !!e[1]?.length))
const same = (a: Order, b: Order) => JSON.stringify(clean(a), Object.keys(clean(a)).sort()) === JSON.stringify(clean(b), Object.keys(clean(b)).sort())

/**
 * PriorityEditor sets, per capability, which providers this location asks
 * first. Providers not listed follow in Cirrus's own order; an empty list is
 * fully automatic. The whole order saves at once.
 */
export function PriorityEditor({
  location,
  etag,
  providers,
  types,
  jobs,
  canManage,
}: {
  location: Location
  etag: string
  providers: Provider[]
  types: ProviderType[]
  jobs: Job[]
  canManage: boolean
}) {
  const saved = React.useMemo(() => clean(location.sources ?? {}), [location.sources])
  const [draft, setDraft] = React.useState<Order>(saved)
  const [base, setBase] = React.useState(saved)
  if (base !== saved) {
    // The location changed on the server (here or elsewhere): start again from it.
    setBase(saved)
    setDraft(saved)
  }
  const { saveSources } = useLocationWrites(location, etag)
  const dirty = !same(draft, saved)
  const caps = CAPABILITIES.filter((c) => PRIORITY_CAPABILITIES.has(c) && offering(c, types, providers).length > 1)
  const name = (slug: string) => providers.find((p) => p.slug === slug)?.name ?? slug

  const set = (cap: string, list: string[]) => setDraft((d) => ({ ...d, [cap]: list }))
  const move = (cap: string, i: number, by: number) => {
    const list = [...(draft[cap] ?? [])]
    const [x] = list.splice(i, 1)
    list.splice(i + by, 0, x!)
    set(cap, list)
  }

  return (
    <div className="flex flex-col gap-3">
      {caps.length === 0 && <p className="text-meta font-normal text-muted">Only one provider offers each capability, so there is no order to choose.</p>}
      <ul className="flex flex-col divide-y divide-subtle rounded-lg border border-subtle bg-surface">
        {caps.map((cap) => {
          const list = draft[cap] ?? []
          const usable = candidates(cap, types, providers, location, jobs)
          const addable = offering(cap, types, providers).filter((p) => !list.includes(p.slug))
          const changed = JSON.stringify(list) !== JSON.stringify(saved[cap] ?? [])
          return (
            <li key={cap} className="flex flex-col gap-2 px-3 py-2.5 md:flex-row md:items-start md:gap-4">
              <div className="w-48 shrink-0 pt-1">
                <span className="text-[13px] font-medium text-primary">{capabilityLabel(cap)}</span>
                {changed && <span className="ml-1.5 text-micro text-accent-fg">changed</span>}
              </div>
              <div className="flex min-w-0 flex-1 flex-col gap-1.5">
                {list.length === 0 ? (
                  <p className="pt-1 text-meta font-normal text-muted">
                    Automatic
                    {usable.length > 0 && <> · {usable.map((p) => p.name).join(', ')} (Cirrus&apos;s ranking)</>}
                  </p>
                ) : (
                  <ol className="flex flex-col gap-1" aria-label={`${capabilityLabel(cap)} order`}>
                    {list.map((slug, i) => {
                      const ok = usable.some((p) => p.slug === slug)
                      return (
                        <li key={slug} className="flex items-center gap-2 rounded-md border border-subtle bg-elevated px-2 py-1">
                          <span className="w-5 font-mono text-micro text-muted tabular">{i + 1}.</span>
                          <span className={cn('min-w-0 flex-1 truncate text-[13px]', ok ? 'text-primary' : 'text-muted line-through')}>{name(slug)}</span>
                          {!ok && <span className="text-micro text-warning-fg">skipped: not usable here</span>}
                          {canManage && (
                            <span className="flex items-center">
                              <IconButton size="icon-sm" label={`Move ${name(slug)} up`} icon={<ArrowUp />} disabled={i === 0} onClick={() => move(cap, i, -1)} />
                              <IconButton size="icon-sm" label={`Move ${name(slug)} down`} icon={<ArrowDown />} disabled={i === list.length - 1} onClick={() => move(cap, i, 1)} />
                              <IconButton
                                size="icon-sm"
                                label={`Remove ${name(slug)}`}
                                icon={<X />}
                                onClick={() =>
                                  set(
                                    cap,
                                    list.filter((s) => s !== slug),
                                  )
                                }
                              />
                            </span>
                          )}
                        </li>
                      )
                    })}
                  </ol>
                )}
                {list.length > 0 && addable.length === 0 && <p className="text-micro font-normal text-muted">Then the remaining providers, in Cirrus&apos;s ranking.</p>}
              </div>
              {canManage && (
                <div className="flex items-center gap-1.5 md:pt-0.5">
                  {addable.length > 0 && (
                    <NativeSelect
                      aria-label={`Add a provider to ${capabilityLabel(cap)}`}
                      value=""
                      onChange={(e) => e.target.value && set(cap, [...list, e.target.value])}
                      className="h-7 w-40 text-meta"
                    >
                      <option value="">{list.length ? 'Add next…' : 'Prefer…'}</option>
                      {addable.map((p) => (
                        <option key={p.slug} value={p.slug}>
                          {p.name}
                          {usable.some((u) => u.id === p.id) ? '' : ' (not usable here)'}
                        </option>
                      ))}
                    </NativeSelect>
                  )}
                  {list.length > 0 && <IconButton size="icon-sm" label={`Make ${capabilityLabel(cap)} automatic`} icon={<RotateCcw />} onClick={() => set(cap, [])} />}
                </div>
              )}
            </li>
          )
        })}
      </ul>
      {saveSources.isError && (
        <Notice tone="danger">
          {isConflict(saveSources.error) ? 'Someone changed this location since the page loaded. Reload the page to see their change, then set the order again.' : errorMessage(saveSources.error)}
        </Notice>
      )}
      {canManage && caps.length > 0 && (
        <div className="flex items-center justify-end gap-2">
          <Button variant="ghost" disabled={!dirty || saveSources.isPending} onClick={() => setDraft(saved)}>
            Discard changes
          </Button>
          <Button variant="primary" disabled={!dirty || saveSources.isPending} onClick={() => saveSources.mutate(clean(draft))}>
            {saveSources.isPending ? 'Saving…' : 'Save order'}
          </Button>
        </div>
      )}
      <span className="sr-only" aria-live="polite">
        {dirty ? 'Unsaved changes to the source order' : ''}
      </span>
    </div>
  )
}
