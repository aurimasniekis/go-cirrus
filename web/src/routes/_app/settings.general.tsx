import { Link, createFileRoute } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { THEMES } from '@/components/shell/themes'
import { Button } from '@/components/ui/button'
import { ErrorState, Skeleton } from '@/components/ui/feedback'
import { KVList } from '@/components/ui/kv-list'
import { Notice } from '@/components/ui/notice'
import { Segmented } from '@/components/ui/segmented'
import { RelativeTime } from '@/components/ui/time'
import { HealthStatus } from '@/features/settings/HealthStatus'
import { Row, SectionForm, SelectField, TextField, type Parsed } from '@/features/settings/SectionForm'
import { SettingsPage, SettingsSection } from '@/features/settings/SettingsPage'
import { Checker } from '@/features/settings/units'
import { api } from '@/lib/api/client'
import { generalSettingsVersionedQuery, healthQuery, locationsQuery, providersQuery, versionQuery } from '@/lib/api/queries'
import type { GeneralSettings } from '@/lib/api/types'
import { formatDateTime } from '@/lib/format'
import { useCan } from '@/lib/session'
import { timeZones } from '@/lib/timezones'
import { setTheme, useUI, type Theme } from '@/lib/ui-store'

export const Route = createFileRoute('/_app/settings/general')({ component: General })

function General() {
  const version = useQuery(versionQuery)
  const seesHealth = useCan('settings:read')
  const theme = useUI((s) => s.theme)
  const v = version.data
  return (
    <SettingsPage title="General" description="This installation: its name, default location, time zone and formats, the contact sent to providers, and how it looks in your browser.">
      {seesHealth && <Preferences />}
      <SettingsSection title="Appearance" description="Kept in this browser.">
        <Segmented label="Theme" value={theme} onValueChange={(t: Theme) => setTheme(t)} options={THEMES.map((t) => ({ value: t.value, label: t.label, icon: <t.icon aria-hidden="true" /> }))} />
      </SettingsSection>
      {seesHealth && <Status />}
      <SettingsSection title="About">
        {version.isPending && <Skeleton className="h-24" />}
        {version.isError && <ErrorState title="The version could not be loaded" error={version.error} onRetry={() => void version.refetch()} className="py-4" />}
        {v && (
          <KVList
            items={[
              { label: 'Version', value: v.version, mono: true },
              v.commit && v.commit !== v.version && { label: 'Commit', value: v.commit + (v.modified ? ' (with local changes)' : ''), mono: true },
              v.date && { label: 'Built from', value: formatDateTime(v.date) },
              { label: 'Platform', value: v.platform, mono: true },
              { label: 'Go', value: v.go_version, mono: true },
            ]}
          />
        )}
      </SettingsSection>
    </SettingsPage>
  )
}

type Values = {
  service_name: string
  timezone: string
  date_format: string
  time_format: string
  week_start: string
  default_location: string
  contact: string
}

function toDraft(g: GeneralSettings): Values {
  return {
    service_name: g.service_name,
    timezone: g.timezone,
    date_format: g.date_format,
    time_format: g.time_format,
    week_start: g.week_start,
    default_location: g.default_location,
    contact: g.contact,
  }
}

const EMAIL = /^[^\s@]+@[^\s@]+\.[^\s@]+$/
const URL_RE = /^https?:\/\/\S+$/

function fromDraft(v: Values, base: GeneralSettings): Parsed<GeneralSettings> {
  const c = new Checker()
  const contact = v.contact.trim()
  c.check(!contact || EMAIL.test(contact) || URL_RE.test(contact), 'contact', 'An email address or an http(s) URL')
  const value: GeneralSettings = {
    ...base,
    service_name: v.service_name.trim(),
    timezone: v.timezone,
    date_format: v.date_format as GeneralSettings['date_format'],
    time_format: v.time_format as GeneralSettings['time_format'],
    week_start: v.week_start as GeneralSettings['week_start'],
    default_location: v.default_location,
    contact,
  }
  return c.ok ? { value } : { errors: c.errors }
}

/** Preferences are the installation's: name, zone, formats, the default location and the contact sent to providers. */
function Preferences() {
  const query = useQuery(generalSettingsVersionedQuery)
  const manage = useCan('settings:manage')
  const locations = useQuery(locationsQuery())
  const providers = useQuery(providersQuery)
  const metNorway = (providers.data ?? []).some((p) => p.type === 'met_norway' && p.enabled)
  return (
    <SectionForm
      noun="The general settings"
      query={query}
      queryKey={generalSettingsVersionedQuery.queryKey}
      invalidate={[['settings']]}
      toDraft={toDraft}
      fromDraft={fromDraft}
      put={(body, etag) => api.putVersioned('/settings/general', { body, ifMatch: etag })}
      readOnly={!manage}
    >
      {(v) => (
        <>
          <SettingsSection title="Installation" description="How this Cirrus names itself, and where it starts.">
            <div className="flex flex-col gap-4">
              <Row>
                <TextField name="service_name" label="Name of this service" placeholder="Cirrus" hint="Shown in the browser title, to MCP clients and in published events." />
                <SelectField
                  name="default_location"
                  label="Default location"
                  options={[
                    { value: '', label: 'The first location' },
                    ...(locations.data ?? []).map((l) => ({ value: l.slug, label: l.name })),
                    ...(v.default_location && locations.data && !locations.data.some((l) => l.slug === v.default_location) ? [{ value: v.default_location, label: `${v.default_location} (removed)` }] : []),
                  ]}
                  hint="Home shows it first, and MCP tools use it when a question names no place."
                />
              </Row>
              <TextField
                name="contact"
                label="Contact"
                placeholder="weather@example.com"
                hint="An email address or URL sent in the User-Agent of every request to a provider, so its operators can reach you before blocking you. MET Norway requires one."
              />
              {!v.contact.trim() && (
                <Notice tone={metNorway ? 'danger' : 'warning'}>
                  {metNorway
                    ? 'MET Norway is enabled but no contact is set: it refuses requests without one. Add an address you read.'
                    : 'No contact is set. MET Norway refuses requests without one, and other providers use it to reach you.'}
                </Notice>
              )}
            </div>
          </SettingsSection>
          <SettingsSection title="Time and display" description="Used by every view, by exports and by what MCP clients are told. A location's own time zone wins for its weather.">
            <div className="flex flex-col gap-4">
              <Row>
                <SelectField name="timezone" label="Time zone" options={zoneOptions(v.timezone)} hint="For locations without a zone of their own, and for the audit log." />
                <SelectField
                  name="week_start"
                  label="Week starts on"
                  options={[
                    { value: 'monday', label: 'Monday' },
                    { value: 'sunday', label: 'Sunday' },
                    { value: 'saturday', label: 'Saturday' },
                  ]}
                />
              </Row>
              <Row>
                <SelectField
                  name="date_format"
                  label="Date format"
                  options={[
                    { value: 'iso', label: '2026-03-12' },
                    { value: 'eu', label: '12/03/2026' },
                    { value: 'us', label: '03/12/2026' },
                  ]}
                />
                <SelectField
                  name="time_format"
                  label="Time format"
                  options={[
                    { value: '24h', label: '24-hour (14:30)' },
                    { value: '12h', label: '12-hour (2:30 pm)' },
                  ]}
                />
              </Row>
              <p className="text-meta font-normal text-muted">
                Units are set under <Link to="/settings/units" className="text-accent-fg underline decoration-accent/40 underline-offset-2 hover:decoration-accent">Units</Link>.
              </p>
            </div>
          </SettingsSection>
        </>
      )}
    </SectionForm>
  )
}

function zoneOptions(current: string) {
  const zones = timeZones()
  return (zones.includes(current) || !current ? zones : [current, ...zones]).map((z) => ({ value: z, label: z.replaceAll('_', ' ') }))
}

function Status() {
  const health = useQuery(healthQuery)
  const h = health.data
  const bad = h?.checks?.filter((c) => c.status !== 'ok') ?? []
  return (
    <SettingsSection
      title="Status"
      actions={
        <Button asChild size="sm">
          <Link to="/settings/health">All checks</Link>
        </Button>
      }
    >
      {health.isPending && <Skeleton className="h-5 w-40" />}
      {health.isError && <ErrorState title="The status could not be loaded" error={health.error} onRetry={() => void health.refetch()} className="py-4" />}
      {h && (
        <div className="flex flex-wrap items-center gap-x-3 gap-y-2 text-[13px] text-secondary">
          <HealthStatus status={h.status} />
          <span>{bad.length === 0 ? `All ${h.checks?.length ?? 0} checks pass` : `Needs attention: ${bad.map((c) => c.name).join(', ')}`}</span>
          <span className="text-muted">
            checked <RelativeTime value={h.checked_at} />
          </span>
        </div>
      )}
    </SettingsSection>
  )
}
