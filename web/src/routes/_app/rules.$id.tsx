import { createFileRoute, Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { BellRing, History } from 'lucide-react'
import { PageContainer, PageHeader } from '@/components/shell/PageHeader'
import { Button } from '@/components/ui/button'
import { ErrorState, Skeleton } from '@/components/ui/feedback'
import { RuleStateBadge } from '@/features/weather/status'
import { useLocations } from '@/features/weather/hooks'
import { RuleEditor } from '@/features/rules/RuleEditor'
import { locationNames } from '@/features/rules/parts'
import { ruleQuery, ruleStatesQuery } from '@/lib/api/queries'

interface Search {
  /** Location to start a new rule with. */
  location?: string
}

export const Route = createFileRoute('/_app/rules/$id')({
  validateSearch: (s: Record<string, unknown>): Search => ({ location: typeof s.location === 'string' && s.location ? s.location : undefined }),
  component: RulePage,
})

function RulePage() {
  const { id } = Route.useParams()
  const { location } = Route.useSearch()
  if (id === 'new') {
    return (
      <PageContainer wide>
        <PageHeader title="New rule" icon={BellRing} back={{ to: '/rules', label: 'Rules' }} description="Conditions on the forecast or the observations that you want to know about." />
        <RuleEditor location={location} />
      </PageContainer>
    )
  }
  return <ExistingRule id={id} />
}

function ExistingRule({ id }: { id: string }) {
  const q = useQuery(ruleQuery(id))
  const states = useQuery(ruleStatesQuery({ rule: id }))
  const { data: locations } = useLocations()
  const names = locationNames(locations)
  const rule = q.data?.data
  return (
    <PageContainer wide>
      <PageHeader
        title={rule?.name ?? 'Rule'}
        icon={BellRing}
        back={{ to: '/rules', label: 'Rules' }}
        description={rule?.description || undefined}
        actions={
          rule && (
            <Button asChild size="sm">
              <Link to="/rules" search={{ tab: 'history', rule: rule.slug }}>
                <History aria-hidden="true" /> History
              </Link>
            </Button>
          )
        }
      />
      {q.isPending && <Skeleton className="h-96" />}
      {q.isError && <ErrorState title="The rule could not be loaded" error={q.error} onRetry={() => void q.refetch()} />}
      {rule && (
        <>
          {(states.data ?? []).length > 0 && (
            <div className="mb-5 flex flex-wrap items-center gap-1.5" aria-label="State at each location">
              {(states.data ?? []).map((s) => (
                <span key={s.location} className="inline-flex items-center gap-1 rounded-sm border border-subtle bg-elevated py-0.5 pr-0.5 pl-1.5 text-meta font-normal text-secondary">
                  {names[s.location] ?? s.location}
                  <RuleStateBadge state={s.state} />
                </span>
              ))}
            </div>
          )}
          {/* A new version (after saving or reloading) starts the form afresh. */}
          <RuleEditor key={`${rule.id}:${rule.version}`} rule={rule} etag={q.data?.etag} onReload={() => q.refetch()} />
        </>
      )}
    </PageContainer>
  )
}
