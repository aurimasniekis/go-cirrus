import { createFileRoute } from '@tanstack/react-router'
import { BellRing, History, ListChecks, TriangleAlert } from 'lucide-react'
import { PageContainer, PageHeader } from '@/components/shell/PageHeader'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { ActiveAlertsPanel, AlertHistoryPanel } from '@/features/rules/AlertsPanel'
import { RuleHistoryPanel } from '@/features/rules/HistoryPanel'
import { RulesPanel } from '@/features/rules/RulesPanel'
import { can, useSession } from '@/lib/session'

const TABS = [
  { value: 'rules', label: 'Weather rules', icon: ListChecks, perm: 'rules:read' },
  { value: 'alerts', label: 'Active alerts', icon: TriangleAlert, perm: 'weather:read' },
  { value: 'alert-history', label: 'Alert history', icon: BellRing, perm: 'weather:read' },
  { value: 'history', label: 'Rule history', icon: History, perm: 'rules:read' },
] as const

type Tab = (typeof TABS)[number]['value']

interface Search {
  tab?: Tab
  /** Location filter of the alert tabs. */
  location?: string
  /** The warning whose sheet is open in Alert history. */
  alert?: string
  /** Rule filter of Rule history. */
  rule?: string
}

const text = (v: unknown) => (typeof v === 'string' && v ? v : undefined)

export const Route = createFileRoute('/_app/rules/')({
  validateSearch: (s: Record<string, unknown>): Search => ({
    tab: TABS.find((t) => t.value === s.tab)?.value,
    location: text(s.location),
    alert: text(s.alert),
    rule: text(s.rule),
  }),
  component: Rules,
})

function Rules() {
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  const { data: me } = useSession()
  const tabs = TABS.filter((t) => can(me, t.perm))
  const first = tabs[0]?.value ?? 'rules'
  const tab = tabs.find((t) => t.value === search.tab)?.value ?? first
  const shows = (t: Tab) => tabs.some((x) => x.value === t)
  const set = (patch: Partial<Search>, replace = true) => void navigate({ search: (s) => ({ ...s, ...patch }), replace })
  return (
    <PageContainer wide>
      <PageHeader
        title="Rules & Alerts"
        icon={BellRing}
        description="Your own weather rules and their state, next to the official warnings issued for your locations. The two are kept apart: a rule is never a warning."
      />
      <Tabs value={tab} onValueChange={(t) => void navigate({ search: (s) => ({ ...s, tab: t === first ? undefined : (t as Tab), alert: undefined }), replace: true })}>
        <TabsList>
          {tabs.map((t) => (
            <TabsTrigger key={t.value} value={t.value}>
              <t.icon aria-hidden="true" strokeWidth={1.75} />
              {t.label}
            </TabsTrigger>
          ))}
        </TabsList>
        {shows('rules') && (
          <TabsContent value="rules" className="pt-6">
            <RulesPanel />
          </TabsContent>
        )}
        {shows('alerts') && (
          <TabsContent value="alerts" className="pt-6">
            <ActiveAlertsPanel location={search.location ?? ''} onLocation={(l) => set({ location: l || undefined })} />
          </TabsContent>
        )}
        {shows('alert-history') && (
          <TabsContent value="alert-history" className="pt-6">
            <AlertHistoryPanel
              location={search.location ?? ''}
              onLocation={(l) => set({ location: l || undefined })}
              selected={search.alert}
              onSelect={(id) => set({ alert: id }, !id)}
            />
          </TabsContent>
        )}
        {shows('history') && (
          <TabsContent value="history" className="pt-6">
            <RuleHistoryPanel rule={search.rule ?? ''} onRule={(r) => set({ rule: r || undefined })} />
          </TabsContent>
        )}
      </Tabs>
    </PageContainer>
  )
}
