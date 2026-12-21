import * as React from 'react'
import { useForm } from '@tanstack/react-form'
import { useQuery } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Chip } from '@/components/ui/chip'
import { Dialog, DialogContent, DialogFooter } from '@/components/ui/dialog'
import { Skeleton } from '@/components/ui/feedback'
import { Field } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Notice } from '@/components/ui/notice'
import { useLocations } from '@/features/weather/hooks'
import { ApiError, api, type Versioned } from '@/lib/api/client'
import { eventTypesQuery } from '@/lib/api/queries'
import type { Webhook, WebhookInput } from '@/lib/api/types'
import { firstError, submitTo } from '@/lib/form'
import { useAppMutation } from '@/lib/mutation'
import { cn } from '@/lib/utils'
import { domainOf, isPattern, matchesPattern, wholeNumber } from './helpers'
import { SwitchRow } from './parts'

interface Values {
  name: string
  slug: string
  url: string
  locations: string[]
  event_types: string[]
  enabled: boolean
  timeout_s: string
  max_attempts: string
}

const FIELDS = ['name', 'slug', 'url', 'locations', 'event_types', 'timeout_s', 'max_attempts'] as const

function initial(w?: Webhook): Values {
  return {
    name: w?.name ?? '',
    slug: w?.slug ?? '',
    url: w?.url ?? '',
    locations: w?.locations ?? [],
    event_types: w?.event_types ?? [],
    enabled: w?.enabled ?? true,
    timeout_s: w?.timeout_s ? String(w.timeout_s) : '',
    max_attempts: w?.max_attempts ? String(w.max_attempts) : '',
  }
}

function toInput(v: Values): WebhookInput {
  return {
    name: v.name.trim(),
    slug: v.slug.trim() || undefined,
    url: v.url.trim(),
    locations: v.locations,
    event_types: v.event_types,
    enabled: v.enabled,
    timeout_s: wholeNumber(v.timeout_s, 1, 60),
    max_attempts: wholeNumber(v.max_attempts, 1, 20),
  }
}

const whole = (min: number, max: number) => ({ value }: { value: string }) => (Number.isNaN(wholeNumber(value, min, max)) ? `A whole number from ${min} to ${max}` : undefined)

/** WebhookDialog creates a webhook, or edits the version it was given. A new webhook's secret goes to `onCreated`, to be shown once. */
export function WebhookDialog({ webhook, onClose, onCreated }: { webhook?: Versioned<Webhook>; onClose: () => void; onCreated: (w: Webhook, secret: string) => void }) {
  const editing = !!webhook
  const save = useAppMutation({
    mutationFn: async (v: Values) => {
      if (webhook) return { webhook: await api.put('/webhooks/{id}', { path: { id: webhook.data.id }, body: toInput(v), ifMatch: webhook.etag }), secret: '' }
      return api.post('/webhooks', { body: toInput(v) })
    },
    invalidate: [['webhook']],
    silentErrors: true,
    forget: true,
    success: (r) => (editing ? `${r.webhook.name} was saved.` : `${r.webhook.name} was created.`),
    onSuccess: (r) => (editing ? onClose() : onCreated(r.webhook, r.secret)),
  })
  const form = useForm({
    defaultValues: initial(webhook?.data),
    canSubmitWhenInvalid: true,
    validators: { onSubmitAsync: ({ value }) => submitTo(() => save.mutateAsync(value), FIELDS) },
  })
  const conflict = save.error instanceof ApiError && save.error.status === 412

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent title={editing ? `Edit ${webhook.data.name}` : 'New webhook'} description="Cirrus sends a signed POST to the address for every published event that matches." size="xl">
        <form
          noValidate
          className="flex flex-col gap-5"
          onSubmit={(e) => {
            e.preventDefault()
            void form.handleSubmit()
          }}
        >
          {conflict ? (
            <Notice tone="danger">Someone else changed this webhook after you opened it. Close the dialog and open it again to see their version.</Notice>
          ) : (
            <form.Subscribe selector={(s) => firstError(s.errors)}>{(error) => error && <Notice tone="danger">{error}</Notice>}</form.Subscribe>
          )}
          <div className="grid gap-4 sm:grid-cols-[2fr_1fr]">
            <form.Field name="name" validators={{ onSubmit: ({ value }) => (value.trim() ? undefined : 'Enter a name') }}>
              {(f) => (
                <Field label="Name" required error={firstError(f.state.meta.errors)}>
                  {(p) => <Input {...p} autoComplete="off" placeholder="Home Assistant" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                </Field>
              )}
            </form.Field>
            <form.Field name="slug" validators={{ onSubmit: ({ value }) => (value.trim() === '' || /^[a-z0-9][a-z0-9_-]*$/.test(value.trim()) ? undefined : 'Lowercase letters, digits, - or _') }}>
              {(f) => (
                <Field label="Slug" hint={editing ? undefined : 'Empty: made from the name.'} error={firstError(f.state.meta.errors)}>
                  {(p) => <Input {...p} autoComplete="off" spellCheck={false} className="font-mono text-[13px]" placeholder="home-assistant" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                </Field>
              )}
            </form.Field>
          </div>
          <form.Field name="url" validators={{ onSubmit: ({ value }) => (/^https?:\/\/[^\s/@]+(\/\S*)?$/.test(value.trim()) ? undefined : 'An http(s) address without credentials, such as https://example.com/hooks/cirrus') }}>
            {(f) => (
              <Field
                label="Address"
                required
                hint="Private and loopback addresses are refused unless their network is allowed in Settings → Network."
                error={firstError(f.state.meta.errors)}
              >
                {(p) => (
                  <Input
                    {...p}
                    type="url"
                    inputMode="url"
                    autoComplete="off"
                    spellCheck={false}
                    className="font-mono text-[13px]"
                    placeholder="https://example.com/hooks/cirrus"
                    value={f.state.value}
                    onBlur={f.handleBlur}
                    onChange={(e) => f.handleChange(e.target.value)}
                  />
                )}
              </Field>
            )}
          </form.Field>

          <form.Field name="event_types">{(f) => <EventTypePicker value={f.state.value} onChange={f.handleChange} error={firstError(f.state.meta.errors)} />}</form.Field>
          <form.Field name="locations">{(f) => <LocationPicker value={f.state.value} onChange={f.handleChange} error={firstError(f.state.meta.errors)} />}</form.Field>

          <div className="grid gap-4 sm:grid-cols-3">
            <form.Field name="timeout_s" validators={{ onSubmit: whole(1, 60) }}>
              {(f) => (
                <Field label="Timeout" hint="Seconds; 10 by default." error={firstError(f.state.meta.errors)}>
                  {(p) => <Input {...p} inputMode="numeric" className="tabular" placeholder="10" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                </Field>
              )}
            </form.Field>
            <form.Field name="max_attempts" validators={{ onSubmit: whole(1, 20) }}>
              {(f) => (
                <Field label="Attempts" hint="Before giving up; 8 by default." error={firstError(f.state.meta.errors)}>
                  {(p) => <Input {...p} inputMode="numeric" className="tabular" placeholder="8" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                </Field>
              )}
            </form.Field>
            <form.Field name="enabled">
              {(f) => (
                <div className="sm:pt-6">
                  <SwitchRow id="webhook-enabled" label="Enabled" checked={f.state.value} onChange={f.handleChange} />
                </div>
              )}
            </form.Field>
          </div>

          <DialogFooter className="mt-1">
            <Button onClick={onClose}>Cancel</Button>
            <form.Subscribe selector={(s) => s.isSubmitting}>
              {(busy) => (
                <Button type="submit" variant="primary" disabled={busy || conflict}>
                  {busy ? 'Saving…' : editing ? 'Save' : 'Create webhook'}
                </Button>
              )}
            </form.Subscribe>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

/** LocationPicker chooses the saved locations whose events are sent; none is every location. */
function LocationPicker({ value, onChange, error }: { value: string[]; onChange: (v: string[]) => void; error?: string }) {
  const locations = useLocations()
  const list = locations.data ?? []
  const gone = value.filter((s) => !list.some((l) => l.slug === s))
  const toggle = (slug: string, on: boolean) => onChange(on ? [...value, slug] : value.filter((x) => x !== slug))
  return (
    <fieldset>
      <div className="mb-1.5 flex items-baseline justify-between gap-3">
        <legend className="text-meta text-secondary">Locations</legend>
        {value.length > 0 && (
          <Button variant="link" size="sm" className="h-auto text-meta" onClick={() => onChange([])}>
            Every location
          </Button>
        )}
      </div>
      <div className="max-h-40 overflow-y-auto rounded-md border border-default px-3 py-1.5">
        {locations.isPending && <Skeleton className="my-1.5 h-12" />}
        {locations.isError && <p className="py-1.5 text-meta text-danger-fg">The locations could not be loaded.</p>}
        <ul aria-label="Locations" className="grid gap-x-4 sm:grid-cols-2">
          {list.map((l) => (
            <li key={l.id} className="flex items-center gap-2.5 py-1">
              <Checkbox id={`wh-loc-${l.id}`} checked={value.includes(l.slug)} onCheckedChange={(on) => toggle(l.slug, on === true)} />
              <label htmlFor={`wh-loc-${l.id}`} className="flex min-w-0 flex-1 items-baseline gap-2 text-[13px] text-primary">
                <span className="truncate">{l.name}</span>
                <span className="font-mono text-micro font-normal text-muted">{l.slug}</span>
              </label>
            </li>
          ))}
          {gone.map((s) => (
            <li key={s} className="flex items-center gap-2.5 py-1">
              <Checkbox id={`wh-loc-gone-${s}`} checked onCheckedChange={() => toggle(s, false)} />
              <label htmlFor={`wh-loc-gone-${s}`} className="font-mono text-[12.5px] text-muted">
                {s} (no longer saved)
              </label>
            </li>
          ))}
        </ul>
      </div>
      <p className={cn('mt-1.5 text-meta font-normal', error ? 'text-danger-fg' : 'text-muted')} role={error ? 'alert' : undefined}>
        {error ?? (value.length === 0
            ? 'None chosen: every location, including ones added later, and provider events, which have no location.'
            : `${value.length} chosen. Provider events have no location, so they are not sent.`)}
      </p>
    </fieldset>
  )
}

/** EventTypePicker chooses event names, or patterns such as alert.* that the server matches like file names. */
function EventTypePicker({ value, onChange, error }: { value: string[]; onChange: (v: string[]) => void; error?: string }) {
  const types = useQuery(eventTypesQuery)
  const [pattern, setPattern] = React.useState('')
  const names = (types.data ?? []).map((t) => t.name).filter((n) => n !== 'webhook.test')
  const custom = value.filter((v) => !names.includes(v))
  const groups = React.useMemo(() => {
    const m = new Map<string, string[]>()
    for (const n of names) m.set(domainOf(n), [...(m.get(domainOf(n)) ?? []), n])
    return [...m.entries()]
  }, [names])
  const draft = pattern.trim()
  const matched = draft ? names.filter((n) => matchesPattern(draft, n)) : []
  const add = () => {
    if (draft && !value.includes(draft)) onChange([...value, draft])
    setPattern('')
  }
  const covered = (n: string) => custom.some((c) => matchesPattern(c, n))
  return (
    <fieldset>
      <div className="mb-1.5 flex items-baseline justify-between gap-3">
        <legend className="text-meta text-secondary">Events</legend>
        {value.length > 0 && (
          <Button variant="link" size="sm" className="h-auto text-meta" onClick={() => onChange([])}>
            Send all
          </Button>
        )}
      </div>
      <div className="rounded-md border border-default px-3 py-2">
        {types.isPending && <Skeleton className="h-16" />}
        <div className="grid gap-x-6 sm:grid-cols-2">
          {groups.map(([group, list]) => (
            <div key={group} className="py-1">
              <p id={`wh-group-${group}`} className="py-0.5 text-micro text-muted capitalize">
                {group === 'alert' ? 'Warnings' : group}
              </p>
              <ul aria-labelledby={`wh-group-${group}`}>
                {list.map((n) => (
                  <li key={n} className="flex items-center gap-2 py-0.5">
                    <Checkbox id={`wh-type-${n}`} checked={value.includes(n)} onCheckedChange={(on) => onChange(on === true ? [...value, n] : value.filter((x) => x !== n))} />
                    <label htmlFor={`wh-type-${n}`} className={cn('truncate font-mono text-[12.5px]', covered(n) && !value.includes(n) ? 'text-muted' : 'text-primary')}>
                      {n}
                      {covered(n) && !value.includes(n) && <span className="font-sans text-micro"> (by pattern)</span>}
                    </label>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </div>
        <div className="mt-1.5 flex flex-col gap-1.5 border-t border-subtle pt-2">
          {custom.length > 0 && (
            <ul aria-label="Patterns" className="flex flex-wrap gap-1.5">
              {custom.map((c) => (
                <li key={c}>
                  <Chip tone="primary" removeLabel={`Remove ${c}`} onRemove={() => onChange(value.filter((x) => x !== c))}>
                    <span className="font-mono">{c}</span>
                  </Chip>
                </li>
              ))}
            </ul>
          )}
          <div className="flex flex-wrap items-center gap-1.5">
            <Input
              aria-label="Pattern"
              aria-describedby="wh-pattern-hint"
              className="h-7 min-w-48 flex-1 font-mono text-[12.5px]"
              placeholder="Pattern, such as alert.* or weather.precipitation_*"
              spellCheck={false}
              value={pattern}
              onChange={(e) => setPattern(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault()
                  if (matched.length) add()
                }
              }}
            />
            <Button size="sm" onClick={add} disabled={!draft || matched.length === 0}>
              <Plus aria-hidden="true" /> Add
            </Button>
          </div>
          <p id="wh-pattern-hint" className="text-micro font-normal text-muted" aria-live="polite">
            {draft ? (matched.length ? `Matches ${matched.join(', ')}.` : 'Matches no event type.') : '* matches any characters, ? one.'}
          </p>
        </div>
      </div>
      <p className={cn('mt-1.5 text-meta font-normal', error ? 'text-danger-fg' : 'text-muted')} role={error ? 'alert' : undefined}>
        {error ?? (value.length === 0 ? 'None chosen: every event (tests only from the Test button).' : `${value.length} chosen${custom.some(isPattern) ? ', patterns included' : ''}.`)}
      </p>
    </fieldset>
  )
}
