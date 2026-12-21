import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { useForm } from '@tanstack/react-form'
import { useNavigate } from '@tanstack/react-router'
import { MapPin, Search } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Dialog, DialogContent, DialogFooter } from '@/components/ui/dialog'
import { Spinner } from '@/components/ui/feedback'
import { Field } from '@/components/ui/field'
import { Input, NativeSelect } from '@/components/ui/input'
import { Notice } from '@/components/ui/notice'
import { api, ApiError } from '@/lib/api/client'
import { placesQuery } from '@/lib/api/queries'
import type { Location, LocationInput, Place } from '@/lib/api/types'
import { firstError, submitTo } from '@/lib/form'
import { useAppMutation } from '@/lib/mutation'
import { timeZones } from '@/lib/timezones'
import { cn } from '@/lib/utils'
import { formatCoords, PRIVACY, slugify } from './model'

interface Values {
  name: string
  slug: string
  latitude: string
  longitude: string
  elevation: string
  timezone: string
  country: string
  admin: string
  privacy: Location['privacy']
  tags: string
}

const FIELDS = ['name', 'slug', 'latitude', 'longitude', 'elevation', 'timezone', 'country', 'privacy', 'tags'] as const

/**
 * AddLocationDialog adds a location: found by name through a provider's place
 * search, or by coordinates typed in. `copy` starts from another location
 * (Duplicate), keeping its sources.
 */
export function AddLocationDialog({ onClose, copy }: { onClose: () => void; copy?: Location }) {
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        title={copy ? `Duplicate ${copy.name}` : 'Add location'}
        description={copy ? 'A new location at the same place, with the same sources.' : 'Find a place by name, or enter its coordinates. Cirrus starts collecting its weather right away.'}
        size="lg"
      >
        <AddForm onClose={onClose} copy={copy} />
      </DialogContent>
    </Dialog>
  )
}

function AddForm({ onClose, copy }: { onClose: () => void; copy?: Location }) {
  const navigate = useNavigate()
  const [manual, setManual] = React.useState(!!copy)
  const [picked, setPicked] = React.useState<Place>()
  const zones = timeZones()
  const browserZone = Intl.DateTimeFormat().resolvedOptions().timeZone
  const save = useAppMutation({
    mutationFn: (body: LocationInput) => api.post('/locations', { body }),
    invalidate: [['locations'], ['jobs']],
    success: (l) => `${l.name} was added. Its weather is being collected.`,
    silentErrors: true,
    onSuccess: (l) => void navigate({ to: '/locations/$id', params: { id: l.slug } }),
  })
  const form = useForm({
    defaultValues: {
      name: copy ? `${copy.name} copy` : '',
      slug: '',
      latitude: copy ? String(copy.latitude) : '',
      longitude: copy ? String(copy.longitude) : '',
      elevation: copy?.elevation !== undefined ? String(copy.elevation) : '',
      timezone: copy?.timezone ?? '',
      country: copy?.country ?? '',
      admin: copy?.admin ?? '',
      privacy: copy?.privacy ?? 'approximate',
      tags: (copy?.tags ?? []).join(', '),
    } as Values,
    canSubmitWhenInvalid: true,
    validators: {
      onSubmitAsync: ({ value: v }) =>
        submitTo(
          () =>
            save.mutateAsync({
              name: v.name.trim(),
              slug: v.slug.trim() || undefined,
              latitude: Number(v.latitude),
              longitude: Number(v.longitude),
              elevation: v.elevation.trim() === '' ? undefined : Number(v.elevation),
              timezone: v.timezone || undefined,
              country: v.country.trim().toUpperCase() || undefined,
              admin: v.admin.trim() || undefined,
              privacy: v.privacy,
              tags: v.tags
                .split(/[,\n]/)
                .map((t) => t.trim())
                .filter(Boolean),
              ...(copy ? { sources: copy.sources, collection: copy.collection, description: copy.description } : {}),
            }),
          FIELDS,
        ),
    },
    onSubmit: onClose,
  })

  const pick = (p: Place) => {
    setPicked(p)
    form.setFieldValue('name', p.name)
    form.setFieldValue('latitude', String(p.latitude))
    form.setFieldValue('longitude', String(p.longitude))
    form.setFieldValue('elevation', p.elevation !== undefined ? String(Math.round(p.elevation)) : '')
    form.setFieldValue('timezone', p.timezone ?? '')
    form.setFieldValue('country', p.country ?? '')
    form.setFieldValue('admin', p.admin ?? '')
  }

  const number = (min: number, max: number, what: string) => ({ value }: { value: string }) => {
    const n = Number(value)
    return value.trim() === '' || !Number.isFinite(n) || n < min || n > max ? `Enter a ${what} between ${min} and ${max}` : undefined
  }

  return (
    <form
      noValidate
      onSubmit={(e) => {
        e.preventDefault()
        void form.handleSubmit()
      }}
      className="flex flex-col gap-4"
    >
      <form.Subscribe selector={(s) => firstError(s.errors)}>{(error) => error && <Notice tone="danger">{error}</Notice>}</form.Subscribe>

      {!manual && !picked && <PlaceSearch onPick={pick} onManual={() => setManual(true)} />}

      {(manual || picked) && (
        <>
          {picked && (
            <div className="flex items-center justify-between gap-3 rounded-md border border-subtle bg-canvas px-3 py-2 text-[13px]">
              <span className="flex min-w-0 items-center gap-2">
                <MapPin className="size-4 shrink-0 text-accent-fg" aria-hidden="true" strokeWidth={1.75} />
                <span className="min-w-0 truncate">
                  <span className="font-medium text-primary">{picked.name}</span>
                  <span className="text-muted"> · {[picked.admin, picked.country].filter(Boolean).join(', ')} · {formatCoords(picked, 3)}</span>
                </span>
              </span>
              <Button size="sm" variant="ghost" onClick={() => setPicked(undefined)}>
                Change
              </Button>
            </div>
          )}
          <div className="grid gap-4 sm:grid-cols-2">
            <form.Field name="name" validators={{ onSubmit: ({ value }) => (value.trim() ? undefined : 'Enter a name') }}>
              {(f) => (
                <Field label="Name" required error={firstError(f.state.meta.errors)} hint="Such as Home or Cabin; you can rename it later.">
                  {(p) => <Input {...p} autoComplete="off" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                </Field>
              )}
            </form.Field>
            <form.Subscribe selector={(s) => s.values.name}>
              {(name) => (
                <form.Field name="slug">
                  {(f) => (
                    <Field label="Slug" error={firstError(f.state.meta.errors)} hint="Names the location in the API, MCP and event subjects.">
                      {(p) => <Input {...p} className="font-mono" autoCapitalize="none" spellCheck={false} placeholder={slugify(name) || 'home'} value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                    </Field>
                  )}
                </form.Field>
              )}
            </form.Subscribe>
          </div>
          {manual && !picked && (
            <div className="grid gap-4 sm:grid-cols-3">
              <form.Field name="latitude" validators={{ onSubmit: number(-90, 90, 'latitude') }}>
                {(f) => (
                  <Field label="Latitude" required error={firstError(f.state.meta.errors)}>
                    {(p) => <Input {...p} inputMode="decimal" className="tabular" placeholder="54.6872" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                  </Field>
                )}
              </form.Field>
              <form.Field name="longitude" validators={{ onSubmit: number(-180, 180, 'longitude') }}>
                {(f) => (
                  <Field label="Longitude" required error={firstError(f.state.meta.errors)}>
                    {(p) => <Input {...p} inputMode="decimal" className="tabular" placeholder="25.2797" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                  </Field>
                )}
              </form.Field>
              <form.Field name="elevation">
                {(f) => (
                  <Field label="Elevation (m)" error={firstError(f.state.meta.errors)} hint="Optional.">
                    {(p) => <Input {...p} inputMode="decimal" className="tabular" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                  </Field>
                )}
              </form.Field>
            </div>
          )}
          <div className="grid gap-4 sm:grid-cols-2">
            <form.Field name="timezone">
              {(f) => (
                <Field label="Time zone" error={firstError(f.state.meta.errors)} hint="Local days and times of this location. Empty: the general setting.">
                  {(p) => (
                    <NativeSelect {...p} value={f.state.value} onChange={(e) => f.handleChange(e.target.value)}>
                      <option value="">Default ({browserZone.replaceAll('_', ' ')} or the general setting)</option>
                      {(f.state.value && !zones.includes(f.state.value) ? [f.state.value, ...zones] : zones).map((z) => (
                        <option key={z} value={z}>
                          {z.replaceAll('_', ' ')}
                        </option>
                      ))}
                    </NativeSelect>
                  )}
                </Field>
              )}
            </form.Field>
            <form.Field name="tags">
              {(f) => (
                <Field label="Tags" error={firstError(f.state.meta.errors)} hint="Separated by commas; sent with events.">
                  {(p) => <Input {...p} autoCapitalize="none" placeholder="family, garden" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                </Field>
              )}
            </form.Field>
          </div>
          <form.Field name="privacy">
            {(f) => <PrivacyChoice value={f.state.value} onChange={f.handleChange} error={firstError(f.state.meta.errors)} />}
          </form.Field>
        </>
      )}

      <DialogFooter className="mt-2">
        <Button onClick={onClose}>Cancel</Button>
        {(manual || picked) && (
          <form.Subscribe selector={(s) => s.isSubmitting}>
            {(busy) => (
              <Button type="submit" variant="primary" disabled={busy}>
                {busy ? 'Adding…' : 'Add location'}
              </Button>
            )}
          </form.Subscribe>
        )}
      </DialogFooter>
    </form>
  )
}

/** PlaceSearch finds places by name through the first provider that can geocode. */
function PlaceSearch({ onPick, onManual }: { onPick: (p: Place) => void; onManual: () => void }) {
  const [text, setText] = React.useState('')
  const [q, setQ] = React.useState('')
  React.useEffect(() => {
    const t = setTimeout(() => setQ(text.trim()), 300)
    return () => clearTimeout(t)
  }, [text])
  const places = useQuery(placesQuery(q))
  const unavailable = places.error instanceof ApiError && places.error.code === 'unavailable'
  const id = React.useId()
  return (
    <div className="flex flex-col gap-2">
      <Field label="Find a place" hint="At least two letters.">
        {(p) => (
          <div className="relative">
            <Search className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted" aria-hidden="true" strokeWidth={1.75} />
            <Input
              {...p}
              type="search"
              autoFocus
              className="pl-8"
              placeholder="Vilnius"
              autoComplete="off"
              aria-controls={`${id}-results`}
              value={text}
              onChange={(e) => setText(e.target.value)}
            />
            {places.isFetching && <Spinner className="absolute top-1/2 right-2.5 -translate-y-1/2" size={14} label="Searching" />}
          </div>
        )}
      </Field>
      {unavailable && <Notice tone="warning">No provider that can search places is configured. Enter the coordinates instead.</Notice>}
      {places.isError && !unavailable && <Notice tone="danger">{places.error.message}</Notice>}
      <ul id={`${id}-results`} aria-label="Places found" aria-busy={places.isFetching} className={cn('flex flex-col overflow-hidden rounded-md border border-subtle', !(places.data?.length && q.length >= 2) && 'hidden')}>
        {(places.data ?? []).map((p) => (
          <li key={`${p.provider}-${p.code ?? ''}-${p.latitude}-${p.longitude}`} className="border-b border-subtle last:border-b-0">
            <button type="button" onClick={() => onPick(p)} className="flex w-full items-center gap-3 px-3 py-2 text-left hover:bg-surface-hover focus-visible:bg-surface-hover focus-visible:outline-none">
              <MapPin className="size-4 shrink-0 text-muted" aria-hidden="true" strokeWidth={1.75} />
              <span className="min-w-0 flex-1">
                <span className="block truncate text-[13px] font-medium text-primary">{p.name}</span>
                <span className="block truncate text-meta font-normal text-muted">
                  {[p.admin, p.country].filter(Boolean).join(', ')}
                  {p.elevation !== undefined && ` · ${Math.round(p.elevation)} m`} · {formatCoords(p, 3)}
                </span>
              </span>
              {p.timezone && <span className="hidden shrink-0 text-meta font-normal text-muted sm:inline">{p.timezone}</span>}
            </button>
          </li>
        ))}
      </ul>
      {q.length >= 2 && places.data?.length === 0 && !places.isFetching && <p className="text-meta font-normal text-muted">No place of that name was found.</p>}
      {places.data && places.data.length > 0 && <p className="text-micro font-normal text-muted">Places found by {places.data[0]!.provider}.</p>}
      <Button variant="link" size="sm" className="self-start" onClick={onManual}>
        Enter coordinates instead
      </Button>
    </div>
  )
}

/** PrivacyChoice picks how much of a location's position may leave management. */
export function PrivacyChoice({ value, onChange, error, disabled }: { value: Location['privacy']; onChange: (v: Location['privacy']) => void; error?: string; disabled?: boolean }) {
  return (
    <fieldset disabled={disabled}>
      <legend className="mb-1.5 text-meta text-secondary">Privacy of the coordinates</legend>
      <div className="divide-y divide-subtle overflow-hidden rounded-md border border-default">
        {PRIVACY.map((o) => (
          <label key={o.value} className="flex cursor-pointer items-start gap-3 px-3 py-2 hover:bg-surface-hover has-checked:bg-accent-soft">
            <input type="radio" name="privacy" value={o.value} checked={value === o.value} onChange={() => onChange(o.value)} className="mt-1 accent-[var(--accent-primary)]" />
            <span>
              <span className="block text-[13px] leading-5 font-medium text-primary">{o.label}</span>
              <span className="block text-meta font-normal text-muted">{o.description}</span>
            </span>
          </label>
        ))}
      </div>
      {error && <p className="mt-1.5 text-meta font-normal text-danger-fg">{error}</p>}
      <p className="mt-1.5 text-meta font-normal text-muted">MCP clients have their own coordinate setting; the coarser of the two wins.</p>
    </fieldset>
  )
}
