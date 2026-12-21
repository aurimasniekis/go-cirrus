import * as React from 'react'
import { useQuery } from '@tanstack/react-query'
import { useForm } from '@tanstack/react-form'
import { useNavigate } from '@tanstack/react-router'
import { Star, Trash2 } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Field } from '@/components/ui/field'
import { Input, NativeSelect, Textarea } from '@/components/ui/input'
import { Notice } from '@/components/ui/notice'
import { Switch } from '@/components/ui/switch'
import { api } from '@/lib/api/client'
import { generalSettingsVersionedQuery } from '@/lib/api/queries'
import type { Location } from '@/lib/api/types'
import { firstError, submitTo } from '@/lib/form'
import { useAppMutation } from '@/lib/mutation'
import { useCan } from '@/lib/session'
import { timeZones } from '@/lib/timezones'
import { PrivacyChoice } from './AddLocationDialog'
import { RemoveDialog } from './LocationsList'
import { toInput, useRemoveLocation } from './model'

interface Values {
  name: string
  slug: string
  description: string
  privacy: Location['privacy']
  tags: string
  timezone: string
  latitude: string
  longitude: string
  elevation: string
  collect: boolean
}

const FIELDS = ['name', 'slug', 'description', 'privacy', 'tags', 'timezone', 'latitude', 'longitude', 'elevation', 'collect'] as const

/**
 * SettingsTab changes a location. Sources and collection overrides are kept
 * as they are: the Sources tab changes them.
 */
export function SettingsTab({ location, etag }: { location: Location; etag: string }) {
  const can = useCan('locations:manage')
  return (
    <div className="flex flex-col gap-4">
      {!can && <Notice tone="neutral">Your role can see this location but not change it.</Notice>}
      {/* A new version resets the form to what was saved. */}
      <LocationForm key={`${location.id}-${location.version}`} location={location} etag={etag} disabled={!can} />
      <DefaultLocation location={location} />
      {can && <Removal location={location} />}
    </div>
  )
}

function LocationForm({ location: l, etag, disabled }: { location: Location; etag: string; disabled: boolean }) {
  const navigate = useNavigate()
  const zones = timeZones()
  const save = useAppMutation({
    mutationFn: (v: Values) =>
      api.put('/locations/{id}', {
        path: { id: l.id },
        ifMatch: etag,
        body: {
          ...toInput(l),
          name: v.name.trim(),
          slug: v.slug.trim(),
          description: v.description.trim(),
          privacy: v.privacy,
          tags: v.tags
            .split(/[,\n]/)
            .map((t) => t.trim())
            .filter(Boolean),
          timezone: v.timezone,
          latitude: Number(v.latitude),
          longitude: Number(v.longitude),
          elevation: v.elevation.trim() === '' ? undefined : Number(v.elevation),
          collect: v.collect,
        },
      }),
    invalidate: [['locations'], ['weather', l.id], ['jobs']],
    success: (saved) => `${saved.name} was saved.`,
    silentErrors: true,
    onSuccess: (saved) => {
      if (saved.slug !== l.slug) void navigate({ to: '/locations/$id', params: { id: saved.slug }, search: { tab: 'settings' }, replace: true })
    },
  })
  const form = useForm({
    defaultValues: {
      name: l.name,
      slug: l.slug,
      description: l.description ?? '',
      privacy: l.privacy,
      tags: (l.tags ?? []).join(', '),
      timezone: l.timezone,
      latitude: String(l.latitude),
      longitude: String(l.longitude),
      elevation: l.elevation !== undefined ? String(l.elevation) : '',
      collect: l.collect,
    } as Values,
    canSubmitWhenInvalid: true,
    validators: { onSubmitAsync: ({ value }) => submitTo(() => save.mutateAsync(value), FIELDS) },
  })
  const number = (min: number, max: number, what: string) => ({ value }: { value: string }) => {
    const n = Number(value)
    return value.trim() === '' || !Number.isFinite(n) || n < min || n > max ? `Enter a ${what} between ${min} and ${max}` : undefined
  }
  const text = (name: 'name' | 'slug', label: string, hint?: string, mono?: boolean) => (
    <form.Field name={name} validators={name === 'name' ? { onSubmit: ({ value }) => (value.trim() ? undefined : 'Enter a name') } : undefined}>
      {(f) => (
        <Field label={label} required error={firstError(f.state.meta.errors)} hint={hint}>
          {(p) => <Input {...p} className={mono ? 'font-mono' : undefined} autoComplete="off" spellCheck={!mono} value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
        </Field>
      )}
    </form.Field>
  )
  return (
    <Card className="p-4">
      <form
        noValidate
        onSubmit={(e) => {
          e.preventDefault()
          void form.handleSubmit()
        }}
      >
        <fieldset disabled={disabled} className="flex flex-col gap-4">
          <legend className="mb-3 text-section text-primary">Location</legend>
          <form.Subscribe selector={(s) => firstError(s.errors)}>{(error) => error && <Notice tone="danger">{error}</Notice>}</form.Subscribe>
          <div className="grid gap-4 sm:grid-cols-2">
            {text('name', 'Name')}
            {text('slug', 'Slug', 'Changing it changes API paths, MCP arguments and event subjects that name this location.', true)}
          </div>
          <form.Field name="description">
            {(f) => (
              <Field label="Description" error={firstError(f.state.meta.errors)} hint="Optional; MCP clients see it.">
                {(p) => <Textarea {...p} minRows={2} value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
              </Field>
            )}
          </form.Field>
          <div className="grid gap-4 sm:grid-cols-3">
            <form.Field name="latitude" validators={{ onSubmit: number(-90, 90, 'latitude') }}>
              {(f) => (
                <Field label="Latitude" required error={firstError(f.state.meta.errors)}>
                  {(p) => <Input {...p} inputMode="decimal" className="tabular" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                </Field>
              )}
            </form.Field>
            <form.Field name="longitude" validators={{ onSubmit: number(-180, 180, 'longitude') }}>
              {(f) => (
                <Field label="Longitude" required error={firstError(f.state.meta.errors)}>
                  {(p) => <Input {...p} inputMode="decimal" className="tabular" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                </Field>
              )}
            </form.Field>
            <form.Field name="elevation">
              {(f) => (
                <Field label="Elevation (m)" error={firstError(f.state.meta.errors)}>
                  {(p) => <Input {...p} inputMode="decimal" className="tabular" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                </Field>
              )}
            </form.Field>
          </div>
          <p className="-mt-2 text-meta font-normal text-muted">Moving a location finds its nearest stations and places again; history already collected stays.</p>
          <div className="grid gap-4 sm:grid-cols-2">
            <form.Field name="timezone">
              {(f) => (
                <Field label="Time zone" error={firstError(f.state.meta.errors)} hint="Local days, sunrise and daily values follow it.">
                  {(p) => (
                    <NativeSelect {...p} value={f.state.value} onChange={(e) => f.handleChange(e.target.value)}>
                      {(zones.includes(f.state.value) ? zones : [f.state.value, ...zones]).map((z) => (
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
                  {(p) => <Input {...p} autoCapitalize="none" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                </Field>
              )}
            </form.Field>
          </div>
          <form.Field name="privacy">{(f) => <PrivacyChoice value={f.state.value} onChange={f.handleChange} error={firstError(f.state.meta.errors)} disabled={disabled} />}</form.Field>
          <form.Field name="collect">
            {(f) => (
              <div className="flex items-start gap-3 text-[13px]">
                <Switch id="loc-collect" checked={f.state.value} onCheckedChange={f.handleChange} className="mt-0.5" />
                <label htmlFor="loc-collect">
                  <span className="block text-primary">Collect weather</span>
                  <span className="block text-meta font-normal text-muted">Off pauses every collection job of this location; what was collected stays.</span>
                </label>
              </div>
            )}
          </form.Field>
          {!disabled && (
            <div className="flex justify-end gap-2">
              <form.Subscribe selector={(s) => [s.isDirty, s.isSubmitting] as const}>
                {([dirty, busy]) => (
                  <>
                    <Button onClick={() => form.reset()} disabled={!dirty || busy}>
                      Discard
                    </Button>
                    <Button type="submit" variant="primary" disabled={!dirty || busy}>
                      {busy ? 'Saving…' : 'Save'}
                    </Button>
                  </>
                )}
              </form.Subscribe>
            </div>
          )}
        </fieldset>
      </form>
    </Card>
  )
}

/** DefaultLocation makes this the location Home and MCP use when none is named. */
function DefaultLocation({ location }: { location: Location }) {
  const canManage = useCan('settings:manage')
  const canRead = useCan('settings:read')
  const general = useQuery({ ...generalSettingsVersionedQuery, enabled: canRead })
  const save = useAppMutation({
    mutationFn: () => api.put('/settings/general', { body: { ...general.data!.data, default_location: location.slug }, ifMatch: general.data!.etag }),
    invalidate: [['settings']],
    success: () => `${location.name} is now the default location.`,
  })
  const isDefault = general.data?.data.default_location === location.slug
  if (!canRead) return null
  return (
    <Card className="flex flex-wrap items-center justify-between gap-3 p-4">
      <div>
        <h2 className="text-section text-primary">Default location</h2>
        <p className="text-meta font-normal text-muted">
          {isDefault ? 'This is the default location: Home shows it first, and MCP tools use it when no location is named.' : 'Home shows the default location first, and MCP tools use it when no location is named.'}
        </p>
      </div>
      {canManage && !isDefault && (
        <Button onClick={() => save.mutate()} disabled={!general.data || save.isPending}>
          <Star aria-hidden="true" /> Make default
        </Button>
      )}
      {isDefault && (
        <span className="inline-flex items-center gap-1.5 text-[13px] text-accent-fg">
          <Star className="size-4 fill-current" aria-hidden="true" /> Default
        </span>
      )}
    </Card>
  )
}

function Removal({ location }: { location: Location }) {
  const navigate = useNavigate()
  const [open, setOpen] = React.useState(false)
  const remove = useRemoveLocation()
  return (
    <Card className="flex flex-wrap items-center justify-between gap-3 border-danger/30 p-4">
      <div className="max-w-prose">
        <h2 className="text-section text-primary">Remove location</h2>
        <p className="text-meta font-normal text-muted">
          Stops collecting and hides it. Its history is kept, and adding the slug again brings it back. To delete the history for good, remove it, then delete it from the removed locations.
        </p>
      </div>
      <Button variant="danger" onClick={() => setOpen(true)}>
        <Trash2 aria-hidden="true" /> Remove…
      </Button>
      {open && (
        <RemoveDialog
          location={location}
          onClose={() => setOpen(false)}
          onConfirm={async () => {
            await remove.mutateAsync({ id: location.id, name: location.name })
            void navigate({ to: '/locations' })
          }}
        />
      )}
    </Card>
  )
}
