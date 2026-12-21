import { Link, createFileRoute } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { Row, SectionForm, SelectField, type Parsed } from '@/features/settings/SectionForm'
import { SettingsPage, SettingsSection } from '@/features/settings/SettingsPage'
import { formatValue } from '@/features/weather/format'
import { api } from '@/lib/api/client'
import { unitSettingsVersionedQuery } from '@/lib/api/queries'
import type { UnitSettings } from '@/lib/api/types'
import { requirePermission } from '@/lib/require'
import { useCan } from '@/lib/session'

export const Route = createFileRoute('/_app/settings/units')({ beforeLoad: requirePermission('settings:read'), component: Units })

type Quantity = Exclude<keyof UnitSettings, 'preset'>
type Values = Record<keyof UnitSettings, string>

/** The presets, as internal/weather/units.go defines them. */
const PRESETS: Record<'metric' | 'imperial' | 'canonical', Record<Quantity, string>> = {
  metric: { temperature: 'celsius', wind_speed: 'ms', precipitation: 'mm', snow: 'cm', pressure: 'hpa', distance: 'km' },
  imperial: { temperature: 'fahrenheit', wind_speed: 'mph', precipitation: 'in', snow: 'in', pressure: 'inhg', distance: 'mi' },
  canonical: { temperature: 'celsius', wind_speed: 'ms', precipitation: 'mm', snow: 'cm', pressure: 'hpa', distance: 'm' },
}

const OPTIONS: Record<Quantity, { label: string; options: { value: string; label: string; symbol: string }[] }> = {
  temperature: {
    label: 'Temperature',
    options: [
      { value: 'celsius', label: 'Celsius (°C)', symbol: '°C' },
      { value: 'fahrenheit', label: 'Fahrenheit (°F)', symbol: '°F' },
    ],
  },
  wind_speed: {
    label: 'Wind speed',
    options: [
      { value: 'ms', label: 'Metres a second (m/s)', symbol: 'm/s' },
      { value: 'kmh', label: 'Kilometres an hour (km/h)', symbol: 'km/h' },
      { value: 'mph', label: 'Miles an hour (mph)', symbol: 'mph' },
      { value: 'kn', label: 'Knots (kn)', symbol: 'kn' },
    ],
  },
  precipitation: {
    label: 'Precipitation',
    options: [
      { value: 'mm', label: 'Millimetres (mm)', symbol: 'mm' },
      { value: 'in', label: 'Inches (in)', symbol: 'in' },
    ],
  },
  snow: {
    label: 'Snow depth and snowfall',
    options: [
      { value: 'cm', label: 'Centimetres (cm)', symbol: 'cm' },
      { value: 'in', label: 'Inches (in)', symbol: 'in' },
    ],
  },
  pressure: {
    label: 'Pressure',
    options: [
      { value: 'hpa', label: 'Hectopascals (hPa)', symbol: 'hPa' },
      { value: 'inhg', label: 'Inches of mercury (inHg)', symbol: 'inHg' },
      { value: 'mmhg', label: 'Millimetres of mercury (mmHg)', symbol: 'mmHg' },
    ],
  },
  distance: {
    label: 'Visibility and distance',
    options: [
      { value: 'm', label: 'Metres (m)', symbol: 'm' },
      { value: 'km', label: 'Kilometres (km)', symbol: 'km' },
      { value: 'mi', label: 'Miles (mi)', symbol: 'mi' },
    ],
  },
}

const QUANTITIES = Object.keys(OPTIONS) as Quantity[]

const toDraft = (u: UnitSettings): Values => ({ ...u })

function fromDraft(v: Values, base: UnitSettings): Parsed<UnitSettings> {
  const preset = v.preset as UnitSettings['preset']
  const units = preset === 'custom' ? v : PRESETS[preset]
  return { value: { ...base, preset, ...(Object.fromEntries(QUANTITIES.map((q) => [q, units[q]])) as Pick<UnitSettings, Quantity>) } }
}

/** An example of each quantity, written in the chosen unit, from canonical values. */
function preview(units: Record<Quantity, string>): string {
  const sym = (q: Quantity) => OPTIONS[q].options.find((o) => o.value === units[q])?.symbol ?? ''
  const t = units.temperature === 'fahrenheit' ? 21.5 * 1.8 + 32 : 21.5
  const w = { ms: 4.2, kmh: 4.2 * 3.6, mph: 4.2 * 2.23694, kn: 4.2 * 1.94384 }[units.wind_speed] ?? 4.2
  const p = units.precipitation === 'in' ? 2.4 / 25.4 : 2.4
  const s = units.snow === 'in' ? 12 / 2.54 : 12
  const hpa = { hpa: 1013.2, inhg: 1013.2 * 0.02953, mmhg: 1013.2 * 0.750062 }[units.pressure] ?? 1013.2
  const d = { m: 10_000, km: 10, mi: 10 / 1.609344 }[units.distance] ?? 10
  return [
    formatValue(t, sym('temperature')),
    `wind ${formatValue(w, sym('wind_speed'))}`,
    `rain ${formatValue(p, sym('precipitation'))}`,
    `snow ${formatValue(s, sym('snow'))}`,
    formatValue(hpa, sym('pressure')),
    `visibility ${formatValue(d, sym('distance'))}`,
  ].join(' · ')
}

function Units() {
  const query = useQuery(unitSettingsVersionedQuery)
  const manage = useCan('settings:manage')
  return (
    <SettingsPage title="Units" description="How weather values are shown in the web interface, exports and MCP answers.">
      <SectionForm
        noun="The units"
        query={query}
        queryKey={unitSettingsVersionedQuery.queryKey}
        invalidate={[['settings'], ['weather']]}
        toDraft={toDraft}
        fromDraft={fromDraft}
        put={(body, etag) => api.putVersioned('/settings/units', { body, ifMatch: etag })}
        readOnly={!manage}
      >
        {(v) => {
          const custom = v.preset === 'custom'
          const shown = custom ? v : PRESETS[v.preset as keyof typeof PRESETS]
          return (
            <>
              <SettingsSection title="Display units" description="Rules, forecast accuracy scores, published events, webhooks and stored data always use canonical units (°C, m/s, mm, cm, hPa, m), whatever is chosen here.">
                <div className="flex flex-col gap-4">
                  <Row>
                    <SelectField
                      name="preset"
                      label="Preset"
                      options={[
                        { value: 'metric', label: 'Metric (°C, m/s, mm, hPa, km)' },
                        { value: 'imperial', label: 'Imperial (°F, mph, in, inHg, mi)' },
                        { value: 'canonical', label: 'Canonical (°C, m/s, mm, hPa, m)' },
                        { value: 'custom', label: 'Custom: choose each' },
                      ]}
                    />
                  </Row>
                  {custom ? (
                    <Row cols={3}>
                      {QUANTITIES.map((q) => (
                        <SelectField key={q} name={q} label={OPTIONS[q].label} options={OPTIONS[q].options} />
                      ))}
                    </Row>
                  ) : (
                    <p className="text-[13px] text-secondary">
                      {QUANTITIES.map((q) => `${OPTIONS[q].label}: ${OPTIONS[q].options.find((o) => o.value === shown[q])?.symbol ?? shown[q]}`).join(' · ')}
                    </p>
                  )}
                  <p className="text-meta font-normal text-muted">
                    Date and time formats are under{' '}
                    <Link to="/settings/general" className="text-accent-fg underline decoration-accent/40 underline-offset-2 hover:decoration-accent">
                      General
                    </Link>
                    ; each location&apos;s weather is shown in its own time zone.
                  </p>
                  <div className="rounded-md border border-subtle bg-canvas px-3 py-2">
                    <p className="text-micro text-muted">Example</p>
                    <p className="font-mono text-[12.5px] text-primary">{preview(shown)}</p>
                  </div>
                </div>
              </SettingsSection>
            </>
          )
        }}
      </SectionForm>
    </SettingsPage>
  )
}
