import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { ChevronDown, ListFilter } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { metricLabel } from '@/features/weather/format'
import { metricsQuery } from '@/lib/api/queries'

/** Metrics left out of pickers: they are flags, not measurements. */
const HIDDEN = new Set(['is_day'])

/**
 * MetricPicker chooses the measurements to show and export. None chosen
 * means all of them. Hourly rows have point metrics, daily rows daily ones.
 */
export function MetricPicker({ resolution, value, onChange }: { resolution: 'hourly' | 'daily'; value: string[]; onChange: (v: string[]) => void }) {
  const metrics = useQuery(metricsQuery)
  const scope = resolution === 'hourly' ? 'point' : 'daily'
  const list = (metrics.data ?? []).filter((m) => m.scope === scope && !HIDDEN.has(m.key))
  // Metrics of the other resolution do not apply; they are kept but not counted.
  const chosen = value.filter((v) => list.some((m) => m.key === v))
  const id = React.useId()
  const toggle = (key: string, on: boolean) => onChange(on ? [...value, key] : value.filter((v) => v !== key))
  return (
    <Popover>
      <PopoverTrigger asChild>
        <Button className="w-full justify-between sm:w-auto">
          <ListFilter aria-hidden="true" />
          {chosen.length === 0 ? 'All measurements' : chosen.length === 1 ? metricLabel(chosen[0]!) : `${chosen.length} measurements`}
          <ChevronDown className="text-muted" aria-hidden="true" />
        </Button>
      </PopoverTrigger>
      <PopoverContent className="w-80 p-0">
        <div className="flex items-center justify-between border-b border-subtle px-3 py-2">
          <p id={`${id}-title`} className="text-meta text-secondary">
            {resolution === 'hourly' ? 'Hourly' : 'Daily'} measurements
          </p>
          <Button variant="link" size="sm" disabled={value.length === 0} onClick={() => onChange([])}>
            Show all
          </Button>
        </div>
        <ul aria-labelledby={`${id}-title`} className="max-h-72 overflow-y-auto p-1.5">
          {list.map((m) => (
            <li key={m.key}>
              <label className="flex h-8 cursor-pointer items-center gap-2.5 rounded-sm px-2 text-[13px] text-primary hover:bg-elevated-hover pointer-coarse:h-11">
                <Checkbox checked={value.includes(m.key)} onCheckedChange={(on) => toggle(m.key, on === true)} />
                <span className="min-w-0 flex-1 truncate">{m.name || metricLabel(m.key)}</span>
                <span className="font-mono text-micro text-muted">{m.key}</span>
              </label>
            </li>
          ))}
          {metrics.isPending && <li className="px-2 py-1.5 text-meta text-muted">Loading…</li>}
        </ul>
      </PopoverContent>
    </Popover>
  )
}
