import * as React from 'react'
import { FlaskConical } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Notice } from '@/components/ui/notice'
import { useLocations } from '@/features/weather/hooks'
import { RuleStateBadge } from '@/features/weather/status'
import { formatClock } from '@/features/weather/format'
import { api, errorMessage } from '@/lib/api/client'
import type { MetricInfo, RuleDefinition, RuleTestResult } from '@/lib/api/types'
import { useAppMutation } from '@/lib/mutation'
import { EvaluationList, MetMark } from './Evaluation'
import { locationNames } from './parts'

/** TestPanel evaluates the definition being edited now, without storing or publishing anything. */
export function TestPanel({ definition, locations, metrics, blocked }: { definition: RuleDefinition | undefined; locations: string[]; metrics?: MetricInfo[]; blocked?: string }) {
  const { data: saved, prefs } = useLocations()
  const names = locationNames(saved)
  const [result, setResult] = React.useState<{ items: RuleTestResult[]; for: string }>()
  const key = JSON.stringify({ definition, locations })
  const test = useAppMutation({
    mutationFn: async (body: { definition: RuleDefinition; locations: string[] }) => (await api.post('/rules/test', { body: { definition: body.definition, locations: body.locations.length ? body.locations : undefined } })).items ?? [],
    silentErrors: true,
    onSuccess: (items) => setResult({ items, for: key }),
  })
  const stale = result && result.for !== key
  const tz = (slug: string) => saved?.find((l) => l.slug === slug)?.timezone ?? prefs?.timezone

  return (
    <section aria-labelledby="rule-test" className="flex flex-col gap-3">
      <div className="flex items-center justify-between gap-2">
        <h2 id="rule-test" className="text-section text-primary">
          Try it now
        </h2>
        <Button size="sm" onClick={() => definition && test.mutate({ definition, locations })} disabled={!definition || !!blocked || test.isPending}>
          <FlaskConical aria-hidden="true" /> {test.isPending ? 'Testing…' : 'Test'}
        </Button>
      </div>
      <p className="text-meta font-normal text-muted">A dry run against the latest data: nothing is stored, no state changes and nothing is published.</p>
      {blocked && <p className="text-meta font-normal text-warning-fg">{blocked}</p>}
      {test.isError && <Notice tone="danger">{errorMessage(test.error)}</Notice>}
      {stale && <p className="text-meta font-normal text-muted">The rule changed since this test; test again to update.</p>}
      {result && (
        <ul className={stale ? 'flex flex-col gap-3 opacity-60' : 'flex flex-col gap-3'} aria-live="polite">
          {result.items.length === 0 && <li className="text-meta font-normal text-muted">No locations to test.</li>}
          {result.items.map((r) => (
            <li key={r.location} className="flex flex-col gap-2">
              <div className="flex flex-wrap items-center gap-2">
                <span className="text-item text-primary">{names[r.location] ?? r.location}</span>
                <span className="text-meta font-normal text-muted">would be</span>
                <RuleStateBadge state={r.would_be} />
                <MetMark met={r.evaluation.met} />
                <span className="ml-auto text-meta font-normal text-muted tabular">at {formatClock(r.evaluation.at, tz(r.location), prefs)}</span>
              </div>
              <EvaluationList evaluation={r.evaluation} conditions={definition?.conditions} metrics={metrics} />
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
