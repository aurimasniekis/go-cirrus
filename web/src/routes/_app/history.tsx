import * as React from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { ChartLine } from 'lucide-react'
import { PageContainer, PageHeader } from '@/components/shell/PageHeader'
import { HistoryView } from '@/features/history/HistoryExplorer'
import { parseFilters, type HistoryFilters } from '@/features/history/filters'
import { requirePermission } from '@/lib/require'

export const Route = createFileRoute('/_app/history')({
  validateSearch: (s: Record<string, unknown>): HistoryFilters => parseFilters(s),
  beforeLoad: requirePermission('weather:read'),
  component: HistoryPage,
})

function HistoryPage() {
  const filters = Route.useSearch()
  const navigate = Route.useNavigate()
  const set = React.useCallback(
    (patch: Partial<HistoryFilters>) =>
      void navigate({
        search: (s) => Object.fromEntries(Object.entries({ ...s, ...patch }).filter(([, v]) => v !== undefined)) as HistoryFilters,
        replace: true,
      }),
    [navigate],
  )
  return (
    <PageContainer>
      <PageHeader title="History" icon={ChartLine} description="What was measured and modeled at a location, how periods compare, and how good the forecasts were." />
      <HistoryView filters={filters} set={set} />
    </PageContainer>
  )
}
