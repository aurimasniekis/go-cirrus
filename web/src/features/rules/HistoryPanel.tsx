import * as React from 'react'
import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { ArrowRight, History } from 'lucide-react'
import { DataTable, type Column } from '@/components/ui/data-table'
import { EmptyState, ErrorState } from '@/components/ui/feedback'
import { Field } from '@/components/ui/field'
import { NativeSelect } from '@/components/ui/input'
import { KVList } from '@/components/ui/kv-list'
import { Sheet, SheetContent } from '@/components/ui/sheet'
import { formatDateTimeIn, formatValue, MISSING } from '@/features/weather/format'
import { useLocations } from '@/features/weather/hooks'
import { RuleStateBadge } from '@/features/weather/status'
import { metricsQuery, ruleHistoryQuery, ruleStatesQuery, rulesQuery } from '@/lib/api/queries'
import type { Location, MetricInfo, Rule, RuleHistoryEntry } from '@/lib/api/types'
import { canonicalSymbol } from './definition'
import { EvaluationList } from './Evaluation'
import { locationNames } from './parts'

/** The metric of a rule's first metric condition: what a history value is a reading of. */
export function valueMetric(rule: Rule | undefined, metrics: readonly MetricInfo[] | undefined): MetricInfo | undefined {
  const c = rule?.definition.conditions?.find((x) => x.metric)
  return c ? metrics?.find((m) => m.key === c.metric) : undefined
}

export function formatCanonical(v: number | undefined | null, info: MetricInfo | undefined) {
  if (v === undefined || v === null) return MISSING
  return formatValue(v, info ? canonicalSymbol(info.quantity) : '', { decimals: Math.abs(v) < 10 && !Number.isInteger(v) ? 1 : 0 })
}

const keyOf = (h: RuleHistoryEntry) => `${h.at}|${h.rule}|${h.location}|${h.to}`

/** RuleHistoryPanel lists rule state changes, newest first. */
export function RuleHistoryPanel({ rule, onRule }: { rule: string; onRule: (slug: string) => void }) {
  const history = useQuery(ruleHistoryQuery({ rule: rule || undefined, limit: 500 }))
  const rules = useQuery(rulesQuery)
  const metrics = useQuery(metricsQuery)
  const { data: locations, prefs } = useLocations()
  const [open, setOpen] = React.useState<RuleHistoryEntry>()
  const names = locationNames(locations)
  const bySlug = new Map((rules.data ?? []).map((r) => [r.slug, r]))
  const tzOf = (slug: string) => locations?.find((l) => l.slug === slug)?.timezone ?? prefs?.timezone

  const columns: Column<RuleHistoryEntry>[] = [
    { id: 'at', header: 'Time', width: '9rem', cell: (h) => <span className="tabular">{formatDateTimeIn(h.at, tzOf(h.location), prefs)}</span> },
    {
      id: 'rule',
      header: 'Rule',
      grow: true,
      cell: (h) => (
        <Link to="/rules/$id" params={{ id: h.rule }} className="truncate text-primary hover:underline" onClick={(e) => e.stopPropagation()}>
          {bySlug.get(h.rule)?.name ?? h.rule}
        </Link>
      ),
    },
    { id: 'location', header: 'Location', width: '9rem', from: 'sm', className: 'md:whitespace-normal', cell: (h) => names[h.location] ?? h.location },
    {
      id: 'change',
      header: 'Change',
      width: '13rem',
      cell: (h) => (
        <span className="inline-flex items-center gap-1">
          {h.from ? <RuleStateBadge state={h.from} /> : <span className="text-muted">New</span>}
          <ArrowRight className="size-3 text-muted" aria-label="to" />
          <RuleStateBadge state={h.to} />
        </span>
      ),
    },
    { id: 'value', header: 'Value (canonical)', width: '9rem', align: 'right', from: 'md', cell: (h) => <span className="tabular">{formatCanonical(h.value, valueMetric(bySlug.get(h.rule), metrics.data))}</span> },
  ]

  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-prose text-[13px] leading-5 text-muted">
        Every time a rule changed state at a location. Values are the reading that decided it, in the canonical unit (°C, m/s, mm, cm, hPa, m, %).
      </p>
      <Field label="Rule" className="w-full sm:w-64">
        {(p) => (
          <NativeSelect {...p} value={rule} onChange={(e) => onRule(e.target.value)}>
            <option value="">All rules</option>
            {(rules.data ?? []).map((r) => (
              <option key={r.id} value={r.slug}>
                {r.name}
              </option>
            ))}
            {rule && rules.data && !bySlug.has(rule) && <option value={rule}>{rule}</option>}
          </NativeSelect>
        )}
      </Field>
      {history.isError ? (
        <ErrorState title="The history could not be loaded" error={history.error} onRetry={() => void history.refetch()} />
      ) : (
        <DataTable
          label="Rule state changes"
          columns={columns}
          rows={history.data}
          rowId={keyOf}
          onRowClick={setOpen}
          selectedId={open ? keyOf(open) : undefined}
          empty={<EmptyState icon={History} title="No state changes yet." description="A row appears each time a rule starts or stops holding at a location." />}
        />
      )}
      <HistorySheet entry={open} rule={open ? bySlug.get(open.rule) : undefined} locations={locations} metrics={metrics.data} onClose={() => setOpen(undefined)} />
    </div>
  )
}

function HistorySheet({ entry, rule, locations, metrics, onClose }: { entry?: RuleHistoryEntry; rule?: Rule; locations?: Location[]; metrics?: MetricInfo[]; onClose: () => void }) {
  const states = useQuery({ ...ruleStatesQuery({ rule: entry?.rule, location: entry?.location }), enabled: !!entry })
  const { prefs } = useLocations()
  const loc = locations?.find((l) => l.slug === entry?.location)
  const tz = loc?.timezone ?? prefs?.timezone
  const st = states.data?.[0]
  return (
    <Sheet open={!!entry} onOpenChange={(o) => !o && onClose()}>
      <SheetContent title={rule?.name ?? entry?.rule ?? 'State change'} description={loc?.name ?? entry?.location} width={480}>
        {entry && (
          <div className="flex flex-col gap-5">
            <KVList
              labelWidth="8rem"
              items={[
                { label: 'When', value: formatDateTimeIn(entry.at, tz, prefs) },
                {
                  label: 'Change',
                  value: (
                    <span className="inline-flex items-center gap-1">
                      {entry.from ? <RuleStateBadge state={entry.from} /> : 'New'} <ArrowRight className="size-3 text-muted" aria-label="to" /> <RuleStateBadge state={entry.to} />
                    </span>
                  ),
                },
                { label: 'Value', value: `${formatCanonical(entry.value, valueMetric(rule, metrics))} (canonical unit)` },
                { label: 'Rule', value: rule ? (rule.summary ?? []).join(rule.definition.match === 'any' ? ' or ' : ' and ') || MISSING : 'Removed' },
              ]}
            />
            <section aria-labelledby="why">
              <h3 id="why" className="mb-1 text-section text-primary">
                Latest evaluation here
              </h3>
              <p className="mb-2 text-meta font-normal text-muted">The history keeps only the value; this is the newest reasoning for this rule at this location, which may be later than the change.</p>
              {states.isError && <ErrorState error={states.error} onRetry={() => void states.refetch()} />}
              {st ? (
                <>
                  <p className="mb-2 flex items-center gap-2 text-[13px] text-secondary">
                    Now <RuleStateBadge state={st.state} /> · evaluated {formatDateTimeIn(st.last_evaluated_at ?? st.details.at, tz, prefs)}
                  </p>
                  <EvaluationList evaluation={st.details} conditions={rule?.definition.conditions} metrics={metrics} />
                </>
              ) : (
                states.isSuccess && <p className="text-meta font-normal text-muted">No current state: the rule was removed, turned off or changed since.</p>
              )}
            </section>
          </div>
        )}
      </SheetContent>
    </Sheet>
  )
}
