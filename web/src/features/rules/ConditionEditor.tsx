import { Trash2 } from 'lucide-react'
import { IconButton } from '@/components/ui/button'
import { Field } from '@/components/ui/field'
import { Input, NativeSelect } from '@/components/ui/input'
import { Segmented } from '@/components/ui/segmented'
import { CONDITIONS, conditionLabel } from '@/features/weather/conditions'
import { metricLabel } from '@/features/weather/format'
import type { MetricInfo, UnitPrefs } from '@/lib/api/types'
import { cn } from '@/lib/utils'
import {
  AGGREGATIONS,
  ALERT_TYPES,
  canonicalSymbol,
  CANONICAL_UNIT,
  metricsForSource,
  MIN_SEVERITIES,
  OPERATORS,
  preferredUnit,
  SOURCES,
  unitsFor,
  unitSymbol,
  type ConditionDraft,
  type DraftErrors,
  type Source,
} from './definition'

/** Toggles is a set of on/off buttons for choosing several values. */
export function Toggles({ label, options, value, onChange, disabled }: { label: string; options: { value: string; label: string }[]; value: string[]; onChange: (v: string[]) => void; disabled?: boolean }) {
  return (
    <div role="group" aria-label={label} className="flex flex-wrap gap-1.5">
      {options.map((o) => {
        const on = value.includes(o.value)
        return (
          <button
            key={o.value}
            type="button"
            aria-pressed={on}
            disabled={disabled}
            onClick={() => onChange(on ? value.filter((v) => v !== o.value) : [...value, o.value])}
            className={cn(
              'inline-flex h-7 items-center rounded-sm border px-2 text-meta font-normal transition-colors outline-none focus-visible:ring-2 focus-visible:ring-accent/40 disabled:opacity-50 pointer-coarse:h-9',
              on ? 'border-accent/40 bg-accent-soft text-accent-fg' : 'border-subtle bg-surface text-secondary hover:bg-surface-hover hover:text-primary',
            )}
          >
            {o.label}
          </button>
        )
      })}
    </div>
  )
}

/** sourceChange moves a condition to another source, keeping what still applies. */
export function sourceChange(c: ConditionDraft, source: Source, metrics: readonly MetricInfo[] | undefined, units: UnitPrefs | undefined): ConditionDraft {
  const next: ConditionDraft = { ...c, source }
  if (source === 'daily') next.test = 'metric'
  if (source !== 'alerts') {
    const allowed = metricsForSource(source, metrics)
    if (!allowed.some((m) => m.key === c.metric)) {
      const prefer = source === 'daily' ? 'temperature_max' : source === 'forecast' ? 'precipitation_probability' : 'temperature'
      return metricChange(next, allowed.find((m) => m.key === prefer)?.key ?? allowed[0]?.key ?? '', metrics, units)
    }
  }
  return next
}

/** metricChange picks a metric and the reader's unit for it. */
export function metricChange(c: ConditionDraft, metric: string, metrics: readonly MetricInfo[] | undefined, units: UnitPrefs | undefined): ConditionDraft {
  const info = metrics?.find((m) => m.key === metric)
  const unit = preferredUnit(info?.quantity, units)
  return {
    ...c,
    metric,
    unit: unit === CANONICAL_UNIT[info?.quantity ?? ''] ? '' : unit,
    aggregation: c.aggregation === 'sum' && info?.kind !== 'accumulation' ? 'max' : c.aggregation,
  }
}

const SCOPE_LABEL: Record<string, string> = { point: 'Weather', air: 'Air quality and pollen', daily: 'Daily' }

export function ConditionEditor({
  condition: c,
  index,
  errors,
  metrics,
  units,
  onChange,
  onRemove,
  readOnly,
}: {
  condition: ConditionDraft
  index: number
  errors: DraftErrors
  metrics: MetricInfo[] | undefined
  units: UnitPrefs | undefined
  onChange: (c: ConditionDraft) => void
  onRemove?: () => void
  readOnly?: boolean
}) {
  const err = (f: string) => errors[`conditions[${index}].${f}`]
  const set = (patch: Partial<ConditionDraft>) => onChange({ ...c, ...patch })
  const allowed = metricsForSource(c.source, metrics)
  const info = metrics?.find((m) => m.key === c.metric)
  const unitOptions = unitsFor(info?.quantity)
  const unitShown = unitSymbol(c.unit || CANONICAL_UNIT[info?.quantity ?? ''] || '')
  const ranged = c.operator === 'between' || c.operator === 'outside'
  const groups = [...new Set(allowed.map((m) => m.scope))]

  return (
    <fieldset className="rounded-lg border border-subtle bg-surface p-3.5 sm:p-4" disabled={readOnly}>
      <legend className="sr-only">Condition {index + 1}</legend>
      <div className="mb-3 flex items-end gap-2">
        <Field label={`Condition ${index + 1}: watch`} className="min-w-0 flex-1 sm:max-w-64">
          {(p) => (
            <NativeSelect {...p} value={c.source} onChange={(e) => onChange(sourceChange(c, e.target.value as Source, metrics, units))}>
              {SOURCES.map((s) => (
                <option key={s.value} value={s.value}>
                  {s.label}
                </option>
              ))}
            </NativeSelect>
          )}
        </Field>
        {c.source !== 'alerts' && c.source !== 'daily' && (
          <Segmented
            label="Test"
            size="sm"
            className="mb-0.5 hidden sm:inline-flex"
            value={c.test}
            onValueChange={(test) => set({ test })}
            options={[
              { value: 'metric', label: 'Threshold' },
              { value: 'condition', label: 'Weather type' },
            ]}
          />
        )}
        <div className="flex-1" />
        {onRemove && <IconButton label={`Remove condition ${index + 1}`} icon={<Trash2 />} size="icon-sm" onClick={onRemove} className="mb-0.5" />}
      </div>
      {c.source !== 'alerts' && c.source !== 'daily' && (
        <Segmented
          label="Test"
          size="sm"
          className="mb-3 sm:hidden"
          value={c.test}
          onValueChange={(test) => set({ test })}
          options={[
            { value: 'metric', label: 'Threshold' },
            { value: 'condition', label: 'Weather type' },
          ]}
        />
      )}

      {c.source === 'alerts' ? (
        <div className="grid gap-3">
          <Field label="Severity" className="sm:max-w-64" error={err('min_severity')}>
            {(p) => (
              <NativeSelect {...p} value={c.minSeverity} onChange={(e) => set({ minSeverity: e.target.value as ConditionDraft['minSeverity'] })}>
                {MIN_SEVERITIES.map((s) => (
                  <option key={s.value} value={s.value}>
                    {s.label}
                  </option>
                ))}
              </NativeSelect>
            )}
          </Field>
          <div>
            <p className="mb-1.5 text-label text-secondary">Warning types</p>
            <Toggles label="Warning types" options={ALERT_TYPES.map((t) => ({ value: t, label: t.replace(/-/g, ' ') }))} value={c.alertTypes} onChange={(alertTypes) => set({ alertTypes })} />
            <p className="mt-1.5 text-meta font-normal text-muted">None chosen: any type. Holds while an official warning that matches is in force for the location.</p>
          </div>
        </div>
      ) : c.test === 'condition' ? (
        <div className="grid gap-3">
          <div>
            <p className="mb-1.5 text-label text-secondary">{c.source === 'forecast' ? 'Any of these is forecast' : 'It is now any of these'}</p>
            <Toggles
              label="Weather types"
              options={CONDITIONS.filter((x) => x !== 'unknown').map((x) => ({ value: x, label: conditionLabel(x) }))}
              value={c.conditions}
              onChange={(conditions) => set({ conditions })}
            />
            {err('conditions') && <p className="mt-1.5 text-meta font-normal text-danger-fg">{err('conditions')}</p>}
          </div>
          {c.source === 'forecast' && <WindowField c={c} set={set} error={err('window_hours')} />}
        </div>
      ) : (
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-6">
          <Field label="Metric" className="col-span-2 sm:col-span-3" error={err('metric')}>
            {(p) => (
              <NativeSelect {...p} value={c.metric} onChange={(e) => onChange(metricChange(c, e.target.value, metrics, units))}>
                {!allowed.some((m) => m.key === c.metric) && <option value={c.metric}>{c.metric ? metricLabel(c.metric) : 'Choose…'}</option>}
                {groups.map((g) => (
                  <optgroup key={g} label={SCOPE_LABEL[g] ?? g}>
                    {allowed
                      .filter((m) => m.scope === g)
                      .map((m) => (
                        <option key={m.key} value={m.key}>
                          {metricLabel(m.key)}
                        </option>
                      ))}
                  </optgroup>
                ))}
              </NativeSelect>
            )}
          </Field>
          {c.source === 'forecast' && (
            <Field label="Over the window" className="col-span-1 sm:col-span-2" error={err('aggregation')}>
              {(p) => (
                <NativeSelect {...p} value={c.aggregation} onChange={(e) => set({ aggregation: e.target.value as ConditionDraft['aggregation'] })}>
                  {AGGREGATIONS.filter((a) => a.value !== 'sum' || info?.kind === 'accumulation' || c.aggregation === 'sum').map((a) => (
                    <option key={a.value} value={a.value}>
                      {a.label}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
          )}
          {c.source === 'forecast' && <WindowField c={c} set={set} error={err('window_hours')} className="col-span-1 sm:col-span-1" />}
          {c.source === 'daily' && (
            <Field label="Day" className="col-span-2 sm:col-span-3" error={err('day_offset')}>
              {(p) => (
                <NativeSelect {...p} value={c.dayOffset} onChange={(e) => set({ dayOffset: e.target.value })}>
                  {Array.from({ length: 10 }, (_, d) => (
                    <option key={d} value={String(d)}>
                      {d === 0 ? 'Today' : d === 1 ? 'Tomorrow' : `In ${d} days`}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
          )}
          <Field label="Is" className="col-span-2 sm:col-span-2">
            {(p) => (
              <NativeSelect {...p} value={c.operator} onChange={(e) => set({ operator: e.target.value as ConditionDraft['operator'] })}>
                {OPERATORS.map((o) => (
                  <option key={o.value} value={o.value}>
                    {o.label} ({o.symbol})
                  </option>
                ))}
              </NativeSelect>
            )}
          </Field>
          <Field label={ranged ? 'From' : 'Value'} className="col-span-1 sm:col-span-1" error={err('value')}>
            {(p) => <Input {...p} inputMode="decimal" value={c.value} onChange={(e) => set({ value: e.target.value })} placeholder="0" className="tabular" />}
          </Field>
          {ranged ? (
            <Field label="To" className="col-span-1 sm:col-span-1" error={err('value2')}>
              {(p) => <Input {...p} inputMode="decimal" value={c.value2} onChange={(e) => set({ value2: e.target.value })} className="tabular" />}
            </Field>
          ) : (
            <div className="hidden sm:col-span-1 sm:block" aria-hidden="true" />
          )}
          <Field label="Unit" className="col-span-1 sm:col-span-1" error={err('unit')}>
            {(p) =>
              unitOptions.length > 1 ? (
                <NativeSelect {...p} value={c.unit || CANONICAL_UNIT[info?.quantity ?? ''] || ''} onChange={(e) => set({ unit: e.target.value === CANONICAL_UNIT[info?.quantity ?? ''] ? '' : e.target.value })}>
                  {unitOptions.map((u) => (
                    <option key={u} value={u}>
                      {unitSymbol(u)}
                    </option>
                  ))}
                </NativeSelect>
              ) : (
                <Input {...p} readOnly value={unitShown || '—'} tabIndex={-1} className="text-muted" />
              )
            }
          </Field>
          <Field label="Hysteresis" className="col-span-1 sm:col-span-1" error={err('hysteresis')}>
            {(p) => <Input {...p} inputMode="decimal" value={c.hysteresis} onChange={(e) => set({ hysteresis: e.target.value })} placeholder="0" className="tabular" />}
          </Field>
          <p className="col-span-2 text-meta font-normal text-muted sm:col-span-6">
            Hysteresis widens the threshold while the rule is triggered, so a value hovering around it does not flap: it resolves only once the value is that far on the other side
            {unitShown ? ` (in ${unitShown})` : ''}. Values are compared in {canonicalSymbol(info?.quantity) || 'the stored unit'}; Cirrus converts yours.
          </p>
        </div>
      )}
    </fieldset>
  )
}

function WindowField({ c, set, error, className }: { c: ConditionDraft; set: (p: Partial<ConditionDraft>) => void; error?: string; className?: string }) {
  return (
    <Field label="Next hours" className={cn('max-w-40', className)} error={error}>
      {(p) => <Input {...p} inputMode="numeric" value={c.windowHours} onChange={(e) => set({ windowHours: e.target.value })} placeholder="24" className="tabular" />}
    </Field>
  )
}
