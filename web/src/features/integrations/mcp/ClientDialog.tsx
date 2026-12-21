import { useForm } from '@tanstack/react-form'
import { useQuery } from '@tanstack/react-query'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Dialog, DialogContent, DialogFooter } from '@/components/ui/dialog'
import { Skeleton } from '@/components/ui/feedback'
import { Field } from '@/components/ui/field'
import { Input, Textarea } from '@/components/ui/input'
import { Notice } from '@/components/ui/notice'
import { Segmented } from '@/components/ui/segmented'
import { useLocations } from '@/features/weather/hooks'
import { ApiError, api, type Versioned } from '@/lib/api/client'
import { mcpToolsQuery } from '@/lib/api/queries'
import type { McpClient, McpClientInput } from '@/lib/api/types'
import { firstError, submitTo } from '@/lib/form'
import { useAppMutation } from '@/lib/mutation'
import { cn } from '@/lib/utils'
import { COORDINATES, endOfDay, groupTools, localDay, wholeNumber } from '../helpers'
import { SwitchRow } from '../parts'

type Coordinates = McpClient['coordinates']

interface Values {
  name: string
  slug: string
  description: string
  enabled: boolean
  allLocations: boolean
  locations: string[]
  arbitrary: boolean
  coordinates: Coordinates
  history: string
  allTools: 'all' | 'some'
  tools: string[]
  rate: string
  expires: string
}

const FIELDS = ['name', 'slug', 'description', 'locations', 'all_locations', 'arbitrary_locations', 'coordinates', 'history_days', 'tools', 'rate_per_minute', 'expires_at'] as const

function initial(c?: McpClient): Values {
  const tools = c?.tools ?? []
  return {
    name: c?.name ?? '',
    slug: c?.slug ?? '',
    description: c?.description ?? '',
    enabled: c?.enabled ?? true,
    allLocations: c?.all_locations ?? false,
    locations: (c?.locations ?? []).map((l) => l.location),
    arbitrary: c?.arbitrary_locations ?? false,
    coordinates: c?.coordinates ?? 'approximate',
    history: c ? String(c.history_days) : '30',
    allTools: tools.length ? 'some' : 'all',
    tools,
    rate: c ? String(c.rate_per_minute) : '',
    expires: localDay(c?.expires_at),
  }
}

function toInput(v: Values): McpClientInput {
  return {
    name: v.name.trim(),
    slug: v.slug.trim() || undefined,
    description: v.description.trim(),
    enabled: v.enabled,
    all_locations: v.allLocations,
    locations: v.allLocations ? [] : v.locations,
    arbitrary_locations: v.arbitrary,
    coordinates: v.coordinates,
    history_days: wholeNumber(v.history, 0, 36600) ?? 30,
    // An empty list is every tool.
    tools: v.allTools === 'all' ? [] : v.tools,
    // Left out: the server's default, 120.
    rate_per_minute: wholeNumber(v.rate, 0, 10000),
    expires_at: endOfDay(v.expires),
  }
}

const whole = (min: number, max: number) => ({ value }: { value: string }) => (Number.isNaN(wholeNumber(value, min, max)) ? `A whole number from ${min} to ${max.toLocaleString('en')}` : undefined)

/** ClientDialog adds an MCP client, or edits the version it was given. A new client's token goes to `onCreated`, to be shown once. */
export function ClientDialog({ client, onClose, onCreated }: { client?: Versioned<McpClient>; onClose: () => void; onCreated: (c: McpClient, token: string) => void }) {
  const editing = !!client
  const save = useAppMutation({
    mutationFn: async (v: Values) => {
      if (client) return { client: await api.put('/mcp-clients/{id}', { path: { id: client.data.id }, body: toInput(v), ifMatch: client.etag }), token: '' }
      return api.post('/mcp-clients', { body: toInput(v) })
    },
    invalidate: [['mcp-clients']],
    silentErrors: true,
    forget: true,
    success: (r) => (editing ? `${r.client.name} was saved.` : `${r.client.name} was added.`),
    onSuccess: (r) => (editing ? onClose() : onCreated(r.client, r.token)),
  })
  const form = useForm({
    defaultValues: initial(client?.data),
    canSubmitWhenInvalid: true,
    validators: { onSubmitAsync: ({ value }) => submitTo(() => save.mutateAsync(value), FIELDS) },
  })
  const conflict = save.error instanceof ApiError && save.error.status === 412

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent
        title={editing ? `Edit ${client.data.name}` : 'New MCP client'}
        description={editing ? undefined : 'An assistant that asks Cirrus about the weather over MCP. It gets a token now; it can only read.'}
        size="xl"
      >
        <form
          noValidate
          className="flex flex-col gap-6"
          onSubmit={(e) => {
            e.preventDefault()
            void form.handleSubmit()
          }}
        >
          {conflict ? (
            <Notice tone="danger">Someone else changed this client after you opened it. Close the dialog and open it again to see their version.</Notice>
          ) : (
            <form.Subscribe selector={(s) => firstError(s.errors)}>{(error) => error && <Notice tone="danger">{error}</Notice>}</form.Subscribe>
          )}

          <fieldset className="flex flex-col gap-4">
            <legend className="sr-only">Client</legend>
            <div className="grid gap-4 sm:grid-cols-[2fr_1fr]">
              <form.Field name="name" validators={{ onSubmit: ({ value }) => (value.trim() ? undefined : 'Enter a name') }}>
                {(f) => (
                  <Field label="Name" required error={firstError(f.state.meta.errors)}>
                    {(p) => <Input {...p} autoComplete="off" placeholder="Claude on my laptop" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                  </Field>
                )}
              </form.Field>
              <form.Field name="slug" validators={{ onSubmit: ({ value }) => (value.trim() === '' || /^[a-z0-9][a-z0-9_-]*$/.test(value.trim()) ? undefined : 'Lowercase letters, digits, - or _') }}>
                {(f) => (
                  <Field label="Slug" hint={editing ? undefined : 'Empty: made from the name.'} error={firstError(f.state.meta.errors)}>
                    {(p) => <Input {...p} autoComplete="off" spellCheck={false} className="font-mono text-[13px]" placeholder="claude-laptop" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                  </Field>
                )}
              </form.Field>
            </div>
            <form.Field name="description">
              {(f) => (
                <Field label="Description" hint="For you: what the client is and who runs it." error={firstError(f.state.meta.errors)}>
                  {(p) => <Textarea {...p} minRows={2} maxRows={5} value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                </Field>
              )}
            </form.Field>
            <form.Field name="enabled">
              {(f) => <SwitchRow id="mcp-enabled" label="Enabled" hint="A disabled client is refused, whatever its tokens." checked={f.state.value} onChange={f.handleChange} />}
            </form.Field>
          </fieldset>

          <fieldset className="flex flex-col gap-3 border-t border-subtle pt-5">
            <legend className="float-left mb-1 text-section text-primary">Locations</legend>
            <form.Field name="allLocations">
              {(f) => <SwitchRow id="mcp-all-locations" label="All saved locations" hint="Including locations added later." checked={f.state.value} onChange={f.handleChange} />}
            </form.Field>
            <form.Subscribe selector={(s) => s.values.allLocations}>
              {(all) => !all && <form.Field name="locations">{(f) => <LocationPicker value={f.state.value} onChange={f.handleChange} error={firstError(f.state.meta.errors)} />}</form.Field>}
            </form.Subscribe>
            <form.Field name="arbitrary">
              {(f) => (
                <SwitchRow
                  id="mcp-arbitrary"
                  label="Arbitrary locations"
                  hint="May ask about any coordinates. Cirrus creates a temporary location for the point (snapped to about 1 km), collects for it, and deletes it after Settings → Collection → Temporary hours. Off by default."
                  checked={f.state.value}
                  onChange={f.handleChange}
                />
              )}
            </form.Field>
          </fieldset>

          <fieldset className="flex flex-col gap-4 border-t border-subtle pt-5">
            <legend className="float-left mb-1 text-section text-primary">Privacy</legend>
            <form.Field name="coordinates">
              {(f) => (
                <div role="radiogroup" aria-labelledby="mcp-coords-label" aria-describedby="mcp-coords-hint">
                  <p id="mcp-coords-label" className="mb-1.5 text-meta text-secondary">
                    Coordinates
                  </p>
                  <div className="grid gap-2 sm:grid-cols-3">
                    {COORDINATES.map((c) => (
                      <label
                        key={c.value}
                        className={cn(
                          'flex cursor-pointer flex-col gap-0.5 rounded-md border px-3 py-2 transition-colors duration-150 ease-standard has-[:focus-visible]:ring-[3px] has-[:focus-visible]:ring-accent/25',
                          f.state.value === c.value ? 'border-accent bg-accent-soft' : 'border-default hover:border-strong',
                        )}
                      >
                        <span className="flex items-center gap-2 text-[13px] font-medium text-primary">
                          <input type="radio" name="mcp-coordinates" value={c.value} checked={f.state.value === c.value} onChange={() => f.handleChange(c.value)} className="accent-[var(--accent-primary)]" />
                          {c.label}
                        </span>
                        <span className="text-meta font-normal text-muted">{c.description}</span>
                      </label>
                    ))}
                  </div>
                  <p id="mcp-coords-hint" className="mt-1.5 text-meta font-normal text-muted">
                    A location&apos;s own privacy still applies, and the coarser of the two wins.
                  </p>
                </div>
              )}
            </form.Field>
            <form.Field name="history" validators={{ onSubmit: whole(0, 36600) }}>
              {(f) => (
                <Field label="History days" hint="How far back it may read history, past forecasts and accuracy. 0: none." error={firstError(f.state.meta.errors)} className="sm:max-w-[16rem]">
                  {(p) => <Input {...p} inputMode="numeric" className="tabular" placeholder="30" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                </Field>
              )}
            </form.Field>
          </fieldset>

          <fieldset className="flex flex-col gap-3 border-t border-subtle pt-5">
            <legend className="float-left mb-1 text-section text-primary">Tools</legend>
            <form.Field name="allTools">
              {(f) => (
                <Segmented
                  label="Tools"
                  value={f.state.value}
                  onValueChange={f.handleChange}
                  className="self-start"
                  options={[
                    { value: 'all', label: 'All tools' },
                    { value: 'some', label: 'Only selected' },
                  ]}
                />
              )}
            </form.Field>
            <form.Subscribe selector={(s) => s.values.allTools}>
              {(all) =>
                all === 'some' ? (
                  <form.Field name="tools" validators={{ onSubmit: ({ value }) => (value.length ? undefined : 'Select at least one tool, or allow all') }}>
                    {(f) => <ToolPicker value={f.state.value} onChange={f.handleChange} error={firstError(f.state.meta.errors)} />}
                  </form.Field>
                ) : (
                  <p className="text-meta font-normal text-muted">Including tools added in later versions of Cirrus.</p>
                )
              }
            </form.Subscribe>
          </fieldset>

          <fieldset className="grid gap-4 border-t border-subtle pt-5 sm:grid-cols-2">
            <legend className="float-left mb-1 text-section text-primary sm:col-span-2">Limits</legend>
            <form.Field name="rate" validators={{ onSubmit: whole(0, 10000) }}>
              {(f) => (
                <Field label="Requests per minute" hint="Empty: the default, 120. 0: no limit." error={firstError(f.state.meta.errors)}>
                  {(p) => <Input {...p} inputMode="numeric" className="tabular" placeholder="120" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                </Field>
              )}
            </form.Field>
            <form.Field name="expires">
              {(f) => (
                <Field label="Stops working after" hint="The end of that day. Empty: never." error={firstError(f.state.meta.errors)}>
                  {(p) => <Input {...p} type="date" value={f.state.value} onBlur={f.handleBlur} onChange={(e) => f.handleChange(e.target.value)} />}
                </Field>
              )}
            </form.Field>
          </fieldset>

          <DialogFooter className="mt-1">
            <Button onClick={onClose}>Cancel</Button>
            <form.Subscribe selector={(s) => s.isSubmitting}>
              {(busy) => (
                <Button type="submit" variant="primary" disabled={busy || conflict}>
                  {busy ? 'Saving…' : editing ? 'Save' : 'Add client'}
                </Button>
              )}
            </form.Subscribe>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  )
}

/** LocationPicker chooses saved locations by slug. */
function LocationPicker({ value, onChange, error }: { value: string[]; onChange: (v: string[]) => void; error?: string }) {
  const locations = useLocations()
  const list = locations.data ?? []
  const gone = value.filter((s) => !list.some((l) => l.slug === s))
  return (
    <div>
      <div className="max-h-48 overflow-y-auto rounded-md border border-default px-3 py-1.5">
        {locations.isPending && <Skeleton className="my-1.5 h-16" />}
        {locations.isError && <p className="py-1.5 text-meta text-danger-fg">The locations could not be loaded.</p>}
        {locations.data?.length === 0 && <p className="py-1.5 text-meta font-normal text-muted">No locations are saved yet.</p>}
        <ul aria-label="Granted locations">
          {list.map((l) => (
            <li key={l.id} className="flex items-center gap-2.5 py-1">
              <Checkbox id={`mcp-loc-${l.id}`} checked={value.includes(l.slug)} onCheckedChange={(on) => onChange(on === true ? [...value, l.slug] : value.filter((x) => x !== l.slug))} />
              <label htmlFor={`mcp-loc-${l.id}`} className="flex min-w-0 flex-1 items-baseline gap-2 text-[13px] text-primary">
                <span className="truncate">{l.name}</span>
                <span className="font-mono text-micro font-normal text-muted">{l.slug}</span>
              </label>
            </li>
          ))}
          {gone.map((s) => (
            <li key={s} className="flex items-center gap-2.5 py-1">
              <Checkbox id={`mcp-loc-gone-${s}`} checked onCheckedChange={() => onChange(value.filter((x) => x !== s))} />
              <label htmlFor={`mcp-loc-gone-${s}`} className="font-mono text-[12.5px] text-muted">
                {s} (no longer saved)
              </label>
            </li>
          ))}
        </ul>
      </div>
      <p className={cn('mt-1.5 text-meta font-normal', error ? 'text-danger-fg' : 'text-muted')} role={error ? 'alert' : undefined}>
        {error ?? (value.length === 0 ? 'None chosen: the client can ask about no saved location.' : `${value.length} chosen. Other locations answer as if they did not exist.`)}
      </p>
    </div>
  )
}

/** ToolPicker chooses the tools a client may call, in the groups of the documentation. */
function ToolPicker({ value, onChange, error }: { value: string[]; onChange: (v: string[]) => void; error?: string }) {
  const tools = useQuery(mcpToolsQuery)
  if (tools.isPending) return <Skeleton className="h-40" />
  const groups = groupTools(tools.data ?? [], value)
  return (
    <div>
      <div className="grid gap-x-6 gap-y-4 rounded-md border border-default p-3 sm:grid-cols-2">
        {groups.map((g) => {
          const names = g.tools.map((t) => t.name)
          const every = names.every((t) => value.includes(t))
          return (
            <fieldset key={g.label}>
              <legend className="mb-1.5 flex w-full items-center justify-between text-micro text-muted">
                {g.label}
                <button
                  type="button"
                  className="rounded-xs text-micro text-muted hover:text-primary focus-visible:ring-[3px] focus-visible:ring-accent/25 focus-visible:outline-none"
                  aria-label={`${every ? 'Clear' : 'Select'} every ${g.label.toLowerCase()} tool`}
                  onClick={() => onChange(every ? value.filter((t) => !names.includes(t)) : [...new Set([...value, ...names])])}
                >
                  {every ? 'None' : 'All'}
                </button>
              </legend>
              <ul className="flex flex-col gap-1.5">
                {g.tools.map((t) => (
                  <li key={t.name} className="flex items-start gap-2.5">
                    <Checkbox
                      id={`tool-${t.name}`}
                      className="mt-0.5"
                      checked={value.includes(t.name)}
                      onCheckedChange={(on) => onChange(on === true ? [...value, t.name] : value.filter((x) => x !== t.name))}
                    />
                    <label htmlFor={`tool-${t.name}`} className="min-w-0">
                      <span className="block font-mono text-[12.5px] text-primary">{t.name}</span>
                      {t.description && <span className="block text-micro font-normal text-muted">{t.description}</span>}
                    </label>
                  </li>
                ))}
              </ul>
            </fieldset>
          )
        })}
      </div>
      <p className={cn('mt-1.5 text-meta font-normal', error ? 'text-danger-fg' : 'text-muted')} role={error ? 'alert' : undefined}>
        {error ?? `${value.length} chosen. The others are hidden from tools/list and refused.`}
      </p>
    </div>
  )
}
