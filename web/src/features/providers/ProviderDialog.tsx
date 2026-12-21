import * as React from 'react'
import { ExternalLink } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogFooter } from '@/components/ui/dialog'
import { Field } from '@/components/ui/field'
import { Input, NativeSelect } from '@/components/ui/input'
import { Notice } from '@/components/ui/notice'
import { Switch } from '@/components/ui/switch'
import { capabilityLabel } from '@/features/weather/format'
import { api, type Versioned } from '@/lib/api/client'
import type { Provider, ProviderInput, ProviderType } from '@/lib/api/types'
import { formatDateTime } from '@/lib/format'
import { serverErrors } from '@/lib/form'
import { useAppMutation } from '@/lib/mutation'
import { LICENSING } from './licensing'

/** Capabilities that are looked up on demand rather than collected on a schedule. */
const ON_DEMAND = new Set(['location_search'])

const FIELDS = ['type', 'name', 'slug', 'api_key', 'clear_api_key', 'accept_terms', 'config.endpoint', 'config.model', 'config.countries', 'config.capabilities', 'config.intervals', 'config.language', 'config.rate_per_minute', 'config.timeout_seconds']

interface Draft {
  type: string
  name: string
  slug: string
  enabled: boolean
  api_key: string
  clear_api_key: boolean
  accept_terms: boolean
  endpoint: string
  air_quality_endpoint: string
  model: string
  language: string
  countries: string
  /** Capabilities switched off; empty: all. */
  off: string[]
  intervals: Record<string, string>
  rate_per_minute: string
  timeout_seconds: string
}

function toDraft(p: Provider | undefined, type: string): Draft {
  const c = p?.config ?? {}
  return {
    type,
    name: p?.name ?? '',
    slug: p?.slug ?? '',
    enabled: p?.enabled ?? true,
    api_key: '',
    clear_api_key: false,
    accept_terms: false,
    endpoint: c.endpoint ?? '',
    air_quality_endpoint: c.air_quality_endpoint ?? '',
    model: c.model ?? '',
    language: c.language ?? '',
    countries: (c.countries ?? []).join(', '),
    off: [],
    intervals: Object.fromEntries(Object.entries(c.intervals ?? {}).map(([k, v]) => [k, String(v)])),
    rate_per_minute: c.rate_per_minute ? String(c.rate_per_minute) : '',
    timeout_seconds: c.timeout_seconds ? String(c.timeout_seconds) : '',
  }
}

type Errors = Record<string, string>

/** build turns the draft into a request body, or says what is wrong with it. */
function build(d: Draft, info: ProviderType, hasKey: boolean, accepted: boolean): { body?: ProviderInput; errors: Errors } {
  const errors: Errors = {}
  const caps = (info.capabilities ?? []).map((c) => c.capability)
  const on = caps.filter((c) => !d.off.includes(c))
  if (!on.length) errors['config.capabilities'] = 'Keep at least one capability'
  const intervals: Record<string, number> = {}
  for (const [cap, text] of Object.entries(d.intervals)) {
    if (!text.trim() || !on.includes(cap)) continue
    const n = Number(text)
    if (!Number.isInteger(n) || n < 1 || n > 10080) errors['config.intervals'] = 'Intervals are whole minutes from 1 to 10080'
    else intervals[cap] = n
  }
  const rate = d.rate_per_minute.trim() ? Number(d.rate_per_minute) : 0
  if (!(rate >= 0 && rate <= 6000)) errors['config.rate_per_minute'] = 'A number from 0 to 6000, or empty for the provider’s limit'
  const timeout = d.timeout_seconds.trim() ? Number(d.timeout_seconds) : 0
  if (!Number.isInteger(timeout) || timeout < 0 || timeout > 120) errors['config.timeout_seconds'] = 'Whole seconds from 1 to 120, or empty for the default'
  const countries = d.countries
    .split(/[\s,]+/)
    .map((c) => c.trim().toUpperCase())
    .filter(Boolean)
  const badCountry = countries.find((c) => !/^[A-Z]{2}$/.test(c))
  if (badCountry) errors['config.countries'] = `${badCountry} is not a two-letter country code`
  if (d.slug.trim() && !/^[a-z0-9][a-z0-9_-]*$/.test(d.slug.trim())) errors.slug = 'Lowercase letters, digits, - or _'
  if (info.credentials === 'required' && !hasKey && !d.api_key.trim()) errors.api_key = `${info.name} needs an API key`
  if (info.terms_acceptance && !accepted && d.enabled && !d.accept_terms) errors.accept_terms = 'Accept the terms to use this provider, or leave it disabled'
  if (Object.keys(errors).length) return { errors }
  return {
    errors,
    body: {
      type: d.type,
      name: d.name.trim() || undefined,
      slug: d.slug.trim() || undefined,
      enabled: d.enabled,
      ...(d.api_key.trim() ? { api_key: d.api_key.trim() } : {}),
      ...(d.clear_api_key && !d.api_key.trim() ? { clear_api_key: true } : {}),
      ...(d.accept_terms ? { accept_terms: true } : {}),
      config: {
        endpoint: d.endpoint.trim() || undefined,
        air_quality_endpoint: d.air_quality_endpoint.trim() || undefined,
        model: d.model || undefined,
        language: d.language.trim() || undefined,
        countries: countries.length ? countries : undefined,
        capabilities: on.length === caps.length ? undefined : on,
        intervals: Object.keys(intervals).length ? intervals : undefined,
        rate_per_minute: rate || undefined,
        timeout_seconds: timeout || undefined,
      },
    },
  }
}

/** ProviderDialog adds a provider instance or changes one. */
export function ProviderDialog({ provider, types, onClose }: { provider?: Versioned<Provider>; types: ProviderType[]; onClose: () => void }) {
  const p = provider?.data
  const [draft, setDraft] = React.useState(() => {
    const d = toDraft(p, p?.type ?? types[0]?.type ?? '')
    if (p?.config.capabilities?.length) {
      const info = types.find((t) => t.type === p.type)
      d.off = (info?.capabilities ?? []).map((c) => c.capability).filter((c) => !p.config.capabilities?.includes(c))
    }
    return d
  })
  const [errors, setErrors] = React.useState<Errors>({})
  const [formError, setFormError] = React.useState<string>()
  const set = <K extends keyof Draft>(k: K, v: Draft[K]) => setDraft((d) => ({ ...d, [k]: v }))
  const info = types.find((t) => t.type === draft.type)
  const accepted = !!p?.terms_accepted_at

  const save = useAppMutation({
    mutationFn: (body: ProviderInput) => (p ? api.put('/providers/{id}', { path: { id: p.id }, ifMatch: provider.etag, body }) : api.post('/providers', { body })),
    invalidate: [['providers'], ['weather'], ['jobs']],
    silentErrors: true,
    success: (r) => (p ? `${r.name} was saved.` : `${r.name} was added.`),
    onSuccess: onClose,
  })

  const submit = (e: React.FormEvent) => {
    e.preventDefault()
    if (!info) return
    const { body, errors: found } = build(draft, info, !!p?.has_api_key, accepted)
    setErrors(found)
    setFormError(undefined)
    if (!body) return
    save.mutate(body, {
      onError: (err) => {
        const s = serverErrors(err, FIELDS)
        setErrors(s.fields)
        setFormError(s.form)
      },
    })
  }

  const caps = info?.capabilities ?? []
  const has = (c: string) => caps.some((x) => x.capability === c)
  const licence = info && LICENSING[info.type]

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={p ? `Change ${p.name}` : 'Add a weather provider'} description={info?.description} size="lg">
        <form noValidate onSubmit={submit} className="flex flex-col gap-5">
          {formError && <Notice tone="danger">{formError}</Notice>}
          {!p && (
            <Field label="Provider" required error={errors.type}>
              {(f) => (
                <NativeSelect
                  {...f}
                  value={draft.type}
                  onChange={(e) => {
                    setDraft(toDraft(undefined, e.target.value))
                    setErrors({})
                  }}
                >
                  {types.map((t) => (
                    <option key={t.type} value={t.type}>
                      {t.name}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
          )}
          {info && (
            <>
              <div className="grid gap-4 sm:grid-cols-2">
                <Field label="Name" hint={`Shown in the interface; empty: ${info.name}.`} error={errors.name}>
                  {(f) => <Input {...f} value={draft.name} placeholder={info.name} maxLength={100} onChange={(e) => set('name', e.target.value)} />}
                </Field>
                <Field label="Slug" hint="Labels collected data, rules and events. Keep it stable." error={errors.slug}>
                  {(f) => <Input {...f} className="font-mono" value={draft.slug} placeholder={p ? p.slug : info.type.replaceAll('_', '-')} onChange={(e) => set('slug', e.target.value)} autoComplete="off" spellCheck={false} />}
                </Field>
              </div>
              <div className="flex items-start gap-3">
                <Switch id="provider-enabled" checked={draft.enabled} onCheckedChange={(v) => set('enabled', v)} className="mt-0.5" aria-describedby="provider-enabled-hint" />
                <label htmlFor="provider-enabled" className="text-[13px] text-primary">
                  Enabled
                  <span id="provider-enabled-hint" className="block text-meta font-normal text-muted">
                    A disabled provider keeps its data and settings but is not asked for anything.
                  </span>
                </label>
              </div>

              {info.terms_acceptance && (
                <Terms info={info} provider={p} checked={draft.accept_terms} onChange={(v) => set('accept_terms', v)} error={errors.accept_terms} />
              )}

              {info.credentials !== 'none' && (
                <fieldset className="flex flex-col gap-3">
                  <legend className="mb-2 text-[13px] font-medium text-primary">API key</legend>
                  <Field
                    label={info.credentials === 'required' ? 'Key' : 'Key (optional)'}
                    required={info.credentials === 'required' && !p?.has_api_key}
                    error={errors.api_key}
                    hint={p?.has_api_key ? 'Leave empty to keep the stored key. It is never shown again.' : 'Stored encrypted; never shown again, only its last characters.'}
                  >
                    {(f) => (
                      <Input
                        {...f}
                        type="password"
                        autoComplete="new-password"
                        className="font-mono"
                        value={draft.api_key}
                        placeholder={p?.has_api_key ? `•••• ${p.api_key_hint ?? ''}` : undefined}
                        onChange={(e) => set('api_key', e.target.value)}
                      />
                    )}
                  </Field>
                  {p?.has_api_key && (
                    <div className="flex items-center gap-2.5">
                      <Checkbox id="provider-clear-key" checked={draft.clear_api_key} disabled={!!draft.api_key} onCheckedChange={(v) => set('clear_api_key', v === true)} />
                      <label htmlFor="provider-clear-key" className="text-[13px] text-primary">
                        Remove the stored key
                      </label>
                    </div>
                  )}
                </fieldset>
              )}

              <fieldset className="flex flex-col gap-4">
                <legend className="mb-2 text-[13px] font-medium text-primary">Connection</legend>
                <Field label="Endpoint" hint={`Empty: ${info.default_endpoint || 'the public endpoint'}. Point it at a self-hosted instance if you run one.`} error={errors['config.endpoint']}>
                  {(f) => <Input {...f} className="font-mono" value={draft.endpoint} placeholder={info.default_endpoint} onChange={(e) => set('endpoint', e.target.value)} spellCheck={false} />}
                </Field>
                {has('air_quality') && (
                  <Field label="Air quality endpoint" hint="Empty: the provider's public air quality endpoint.">
                    {(f) => <Input {...f} className="font-mono" value={draft.air_quality_endpoint} onChange={(e) => set('air_quality_endpoint', e.target.value)} spellCheck={false} />}
                  </Field>
                )}
                <div className="grid gap-4 sm:grid-cols-3">
                  {!!info.models?.length && (
                    <Field label="Model" error={errors['config.model']}>
                      {(f) => (
                        <NativeSelect {...f} value={draft.model} onChange={(e) => set('model', e.target.value)}>
                          <option value="">Provider default</option>
                          {info.models?.map((m) => (
                            <option key={m} value={m}>
                              {m}
                            </option>
                          ))}
                        </NativeSelect>
                      )}
                    </Field>
                  )}
                  <Field label="Requests a minute" hint="Empty: the provider's limit." error={errors['config.rate_per_minute']}>
                    {(f) => <Input {...f} inputMode="decimal" value={draft.rate_per_minute} placeholder="Default" onChange={(e) => set('rate_per_minute', e.target.value)} />}
                  </Field>
                  <Field label="Timeout" hint="Seconds per request." error={errors['config.timeout_seconds']}>
                    {(f) => <Input {...f} inputMode="numeric" value={draft.timeout_seconds} placeholder="Default" onChange={(e) => set('timeout_seconds', e.target.value)} />}
                  </Field>
                </div>
              </fieldset>

              {has('weather_alerts') && (
                <fieldset className="grid gap-4 sm:grid-cols-[2fr_1fr]">
                  <legend className="mb-2 text-[13px] font-medium text-primary">Warnings</legend>
                  <Field label="Countries" hint="Two-letter codes, such as LT, LV. Empty: the countries of your locations." error={errors['config.countries']}>
                    {(f) => <Input {...f} className="font-mono uppercase" value={draft.countries} placeholder="LT" onChange={(e) => set('countries', e.target.value)} />}
                  </Field>
                  <Field label="Language" hint="Preferred, such as en or lt." error={errors['config.language']}>
                    {(f) => <Input {...f} className="font-mono" value={draft.language} placeholder="en" maxLength={10} onChange={(e) => set('language', e.target.value)} />}
                  </Field>
                </fieldset>
              )}

              <fieldset>
                <legend className="mb-1 text-[13px] font-medium text-primary">Capabilities</legend>
                <p className="mb-2 text-meta font-normal text-muted">What Cirrus uses this provider for, and how often it asks. Empty intervals use Cirrus's defaults.</p>
                <ul className="divide-y divide-subtle rounded-md border border-default">
                  {caps.map((c) => {
                    const on = !draft.off.includes(c.capability)
                    const id = `cap-${c.capability}`
                    const collected = (info.collected ?? []).some((x) => x.capability === c.capability) && !ON_DEMAND.has(c.capability)
                    return (
                      <li key={c.capability} className="flex flex-wrap items-center gap-x-3 gap-y-1.5 px-3 py-2">
                        <Checkbox id={id} checked={on} onCheckedChange={(v) => set('off', v === true ? draft.off.filter((x) => x !== c.capability) : [...draft.off, c.capability])} />
                        <label htmlFor={id} className="min-w-0 flex-1 text-[13px] text-primary">
                          {capabilityLabel(c.capability)}
                          {c.notes && <span className="block text-micro font-normal text-muted">{c.notes}</span>}
                        </label>
                        <ModeBadge spec={c} />
                        {collected && (
                          <span className="flex items-center gap-1.5">
                            <Input
                              aria-label={`Interval of ${capabilityLabel(c.capability)}, minutes`}
                              inputMode="numeric"
                              className="h-7 w-20 text-right tabular"
                              disabled={!on}
                              placeholder="Default"
                              value={draft.intervals[c.capability] ?? ''}
                              onChange={(e) => set('intervals', { ...draft.intervals, [c.capability]: e.target.value })}
                            />
                            <span className="text-micro text-muted">min</span>
                          </span>
                        )}
                      </li>
                    )
                  })}
                </ul>
                {(errors['config.capabilities'] || errors['config.intervals']) && (
                  <p role="alert" className="mt-1.5 text-meta font-normal text-danger-fg">
                    {errors['config.capabilities'] ?? errors['config.intervals']}
                  </p>
                )}
              </fieldset>

              {licence && (
                <div className="rounded-md border border-subtle bg-canvas px-3 py-2.5 text-meta font-normal text-secondary">
                  <p className="font-medium text-primary">Licence: {licence.headline}</p>
                  <ul className="mt-1 list-disc space-y-0.5 pl-4">
                    {licence.points.map((x) => (
                      <li key={x}>{x}</li>
                    ))}
                  </ul>
                </div>
              )}
            </>
          )}
          <DialogFooter className="mt-1">
            <Button onClick={onClose}>Cancel</Button>
            <Button type="submit" variant="primary" disabled={save.isPending || !info}>
              {save.isPending ? 'Saving…' : p ? 'Save' : 'Add provider'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

/** Terms asks a person to accept the provider's terms of service, once. */
function Terms({ info, provider, checked, onChange, error }: { info: ProviderType; provider?: Provider; checked: boolean; onChange: (v: boolean) => void; error?: string }) {
  if (provider?.terms_accepted_at)
    return (
      <Notice tone="success">
        Terms accepted by {provider.terms_accepted_by || 'an unknown user'} on {formatDateTime(provider.terms_accepted_at)}.
      </Notice>
    )
  return (
    <div className="flex flex-col gap-2 rounded-md border border-default px-3 py-2.5">
      <p className="text-meta font-normal text-secondary">
        {info.name} stays unusable until a person reads and accepts its terms of service. Cirrus records who accepted them and when, in the provider and in the audit log.
      </p>
      <div className="flex items-start gap-2.5 text-[13px] text-primary">
        <Checkbox id="provider-accept-terms" checked={checked} onCheckedChange={(v) => onChange(v === true)} className="mt-0.5" aria-invalid={error ? true : undefined} />
        <label htmlFor="provider-accept-terms">
          I have read and accept {info.name}&apos;s{' '}
          <a href={info.terms_url} target="_blank" rel="noreferrer" className="inline-flex items-center gap-0.5 text-accent-fg hover:underline">
            terms of service <ExternalLink aria-hidden="true" className="size-3" />
          </a>
        </label>
      </div>
      {error && (
        <p role="alert" className="text-meta font-normal text-danger-fg">
          {error}
        </p>
      )}
    </div>
  )
}

const MODE: Record<string, { label: string; title: string }> = {
  native: { label: 'Native', title: 'The provider supplies it directly' },
  derived: { label: 'Derived', title: 'Computed by Cirrus from what the provider supplies' },
  separate: { label: 'Separate API', title: 'From another API of the provider, asked separately' },
}

/** ModeBadge says how a capability comes from the provider, and where it is limited to a region. */
export function ModeBadge({ spec }: { spec: { mode: string; regional?: string } }) {
  const m = MODE[spec.mode] ?? { label: spec.mode, title: '' }
  return (
    <span className="flex shrink-0 items-center gap-1">
      <Badge tone={spec.mode === 'derived' ? 'neutral' : spec.mode === 'separate' ? 'accent' : 'success'} title={m.title}>
        {m.label}
      </Badge>
      {spec.regional && <Badge tone="warning">{spec.regional} only</Badge>}
    </span>
  )
}
