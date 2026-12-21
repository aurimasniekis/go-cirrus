import { createFileRoute } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { Row, SectionForm, TextField, type Parsed } from '@/features/settings/SectionForm'
import { SettingsPage, SettingsSection } from '@/features/settings/SettingsPage'
import { Checker, shown } from '@/features/settings/units'
import { api } from '@/lib/api/client'
import { retentionSettingsVersionedQuery } from '@/lib/api/queries'
import type { RetentionSettings } from '@/lib/api/types'
import { requirePermission } from '@/lib/require'
import { useCan } from '@/lib/session'

export const Route = createFileRoute('/_app/settings/retention')({ beforeLoad: requirePermission('settings:read'), component: Retention })

const KEYS = [
  'observations_days',
  'snapshots_days',
  'air_quality_days',
  'alerts_days',
  'removed_locations_days',
  'rule_history_days',
  'deliveries_days',
  'requests_days',
  'attempts_days',
  'audit_days',
] as const satisfies readonly (keyof RetentionSettings)[]

type Values = Record<(typeof KEYS)[number], string>

const toDraft = (r: RetentionSettings): Values => Object.fromEntries(KEYS.map((k) => [k, shown(r[k])])) as Values

const DAYS = { whole: true, message: 'A whole number of days, or empty to keep forever' }

function fromDraft(v: Values, base: RetentionSettings): Parsed<RetentionSettings> {
  const c = new Checker()
  const value: RetentionSettings = { ...base }
  for (const k of KEYS) value[k] = c.number(k, v[k], k === 'attempts_days' ? { whole: true, min: 1, required: true, message: 'A whole number of days, at least 1' } : DAYS)
  return c.ok ? { value } : { errors: c.errors }
}

function Retention() {
  const query = useQuery(retentionSettingsVersionedQuery)
  const manage = useCan('settings:manage')
  return (
    <SettingsPage
      title="Storage & Retention"
      description="How long Cirrus keeps what it collects and logs. Leave a field empty to keep the records forever. Older records are deleted in the background."
    >
      <SectionForm
        noun="The retention"
        query={query}
        queryKey={retentionSettingsVersionedQuery.queryKey}
        invalidate={[['settings', 'retention']]}
        toDraft={toDraft}
        fromDraft={fromDraft}
        put={(body, etag) => api.putVersioned('/settings/retention', { body, ifMatch: etag })}
        readOnly={!manage}
      >
        {() => (
          <>
            <SettingsSection title="Weather data" description="The history and forecasts collected for your locations.">
              <div className="flex flex-col gap-4">
                <Row>
                  <TextField name="observations_days" label="Observations and daily summaries" unit="days" number="whole" placeholder="Forever" hint="The history the History page and statistics read." />
                  <TextField
                    name="snapshots_days"
                    label="Forecast snapshots"
                    unit="days"
                    number="whole"
                    placeholder="Forever"
                    hint="Past forecasts: forecast accuracy and “how did the forecast change” need them."
                  />
                </Row>
                <Row>
                  <TextField name="air_quality_days" label="Air quality and pollen" unit="days" number="whole" placeholder="Forever" />
                  <TextField name="alerts_days" label="Ended official warnings" unit="days" number="whole" placeholder="Forever" hint="Warnings in force are always kept." />
                </Row>
                <Row>
                  <TextField
                    name="removed_locations_days"
                    label="Removed locations"
                    unit="days"
                    number="whole"
                    placeholder="Kept"
                    hint="A removed location and its history are deleted after this; empty keeps them, so adding it again restores its history."
                  />
                </Row>
              </div>
            </SettingsSection>
            <SettingsSection title="Rules and publishing">
              <Row>
                <TextField name="rule_history_days" label="Rule state changes" unit="days" number="whole" placeholder="Forever" />
                <TextField name="deliveries_days" label="Published events and webhook deliveries" unit="days" number="whole" placeholder="Forever" />
              </Row>
            </SettingsSection>
            <SettingsSection title="Logs">
              <div className="flex flex-col gap-4">
                <Row>
                  <TextField name="requests_days" label="MCP request log" unit="days" number="whole" placeholder="Forever" />
                  <TextField name="attempts_days" label="Collection attempts" unit="days" number="whole" hint="Each request to a provider, with its outcome; kept briefly for diagnostics." />
                </Row>
                <Row>
                  <TextField name="audit_days" label="Audit log" unit="days" number="whole" placeholder="Forever" hint="The chain stays verifiable from the oldest kept entry." />
                </Row>
              </div>
            </SettingsSection>
          </>
        )}
      </SectionForm>
    </SettingsPage>
  )
}
