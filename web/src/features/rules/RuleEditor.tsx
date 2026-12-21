import * as React from 'react'
import { Link, useBlocker, useNavigate } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { Braces, ListChecks, Plus } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { CodeEditor } from '@/components/ui/code-editor'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Field } from '@/components/ui/field'
import { Input, NativeSelect, Textarea } from '@/components/ui/input'
import { Notice } from '@/components/ui/notice'
import { Segmented } from '@/components/ui/segmented'
import { Switch } from '@/components/ui/switch'
import { useLocations } from '@/features/weather/hooks'
import { api, ApiError, errorMessage } from '@/lib/api/client'
import { metricsQuery } from '@/lib/api/queries'
import type { Rule, RuleDefinition, RuleInput } from '@/lib/api/types'
import { useAppMutation } from '@/lib/mutation'
import { useCan } from '@/lib/session'
import { ConditionEditor, Toggles } from './ConditionEditor'
import { fieldOfServerError, fromDefinition, MAX_CONDITIONS, newCondition, newDefinition, summarize, toDefinition, type DefinitionDraft, type DraftErrors } from './definition'
import { OwnThresholds, RULE_SEVERITIES } from './parts'
import { TestPanel } from './TestPanel'

interface Meta {
  name: string
  slug: string
  description: string
  enabled: boolean
  publish: boolean
  severity: Rule['severity']
  locations: string[]
}

const metaOf = (r?: Rule, location?: string): Meta => ({
  name: r?.name ?? '',
  slug: r?.slug ?? '',
  description: r?.description ?? '',
  enabled: r?.enabled ?? true,
  publish: r?.publish ?? false,
  severity: r?.severity ?? 'info',
  locations: r ? (r.locations ?? []) : location ? [location] : [],
})

const META_FIELDS = ['name', 'slug', 'description', 'severity', 'locations', 'enabled', 'publish']

/** RuleEditor creates a rule (no `rule`) or changes one, built from conditions or written as JSON. */
export function RuleEditor({ rule, etag, location, onReload }: { rule?: Rule; etag?: string; location?: string; onReload?: () => Promise<unknown> }) {
  const navigate = useNavigate()
  const manage = useCan('rules:manage')
  const metrics = useQuery(metricsQuery)
  const { data: locations, prefs } = useLocations()
  const [meta, setMeta] = React.useState<Meta>(() => metaOf(rule, location))
  const [draft, setDraft] = React.useState<DefinitionDraft>(() => (rule ? fromDefinition(rule.definition) : newDefinition()))
  const [mode, setMode] = React.useState<'builder' | 'json'>('builder')
  const [json, setJson] = React.useState('')
  const [jsonError, setJsonError] = React.useState<string>()
  const [showErrors, setShowErrors] = React.useState(false)
  const [server, setServer] = React.useState<DraftErrors>({})
  const [formError, setFormError] = React.useState<string>()
  const [conflict, setConflict] = React.useState(false)
  const [dirty, setDirty] = React.useState(false)
  const [slugTouched, setSlugTouched] = React.useState(!!rule)
  const uid = React.useId()

  const built = React.useMemo(() => toDefinition(draft, metrics.data), [draft, metrics.data])
  // In the JSON view the text is the definition; the builder follows when it parses.
  const parsed = React.useMemo((): { value?: RuleDefinition; error?: string } => {
    if (mode !== 'json') return {}
    try {
      const v = JSON.parse(json) as RuleDefinition
      if (!v || typeof v !== 'object' || Array.isArray(v)) return { error: 'The definition is a JSON object' }
      return { value: v }
    } catch (e) {
      return { error: e instanceof Error ? e.message : 'Not valid JSON' }
    }
  }, [mode, json])
  const definition = mode === 'json' ? parsed.value : built.value
  const clientErrors: DraftErrors = mode === 'json' ? {} : built.errors
  const errors: DraftErrors = { ...(showErrors ? clientErrors : {}), ...server }
  const metaError = (f: string) => errors[f]

  const touch = () => {
    setDirty(true)
    setFormError(undefined)
  }
  const setM = (patch: Partial<Meta>) => {
    touch()
    setMeta((m) => ({ ...m, ...patch }))
    setServer((s) => Object.fromEntries(Object.entries(s).filter(([k]) => !(k in patch))))
  }
  const setD = (fn: (d: DefinitionDraft) => DefinitionDraft) => {
    touch()
    setDraft(fn)
    setServer((s) => Object.fromEntries(Object.entries(s).filter(([k]) => META_FIELDS.includes(k))))
  }

  const toJson = () => {
    setJson(JSON.stringify(built.value, null, 2))
    setJsonError(undefined)
    setMode('json')
  }
  const toBuilder = () => {
    if (parsed.error || !parsed.value) {
      setJsonError(parsed.error ?? 'Not valid JSON')
      return
    }
    setDraft(fromDefinition(parsed.value))
    setJsonError(undefined)
    setMode('builder')
  }

  const save = useAppMutation({
    mutationFn: async (body: RuleInput) => (rule ? api.put('/rules/{id}', { path: { id: rule.id }, body, ifMatch: etag }) : api.post('/rules', { body })),
    invalidate: [['rules'], ['rule-states'], ['rule-history']],
    silentErrors: true,
    success: (r) => (rule ? `${r.name} was saved.` : `${r.name} was added.`),
    onSuccess: (r) => {
      setDirty(false)
      // Wait a tick so the blocker sees the form clean.
      setTimeout(() => void navigate({ to: '/rules/$id', params: { id: r.slug }, replace: true }))
    },
  })

  const submit = () => {
    setShowErrors(true)
    setFormError(undefined)
    if (mode === 'json' && !parsed.value) return setFormError(`The JSON cannot be read: ${parsed.error ?? 'empty'}`)
    const local: DraftErrors = { ...clientErrors }
    if (!meta.name.trim()) local.name = 'Give the rule a name'
    if (Object.keys(local).length) {
      setServer({})
      if (local.name) setServer({ name: local.name })
      return setFormError('Some fields need attention.')
    }
    save.mutate(
      {
        name: meta.name.trim(),
        slug: meta.slug.trim() || undefined,
        description: meta.description.trim(),
        enabled: meta.enabled,
        publish: meta.publish,
        severity: meta.severity,
        locations: meta.locations,
        definition: definition!,
      },
      {
        onError: (e) => {
          if (e instanceof ApiError && e.status === 412) {
            setConflict(true)
            return setFormError('Someone else changed this rule since you opened it. Reload to see their version; your changes here would be lost.')
          }
          const fields = e instanceof ApiError ? e.fieldErrors() : {}
          const mapped = Object.fromEntries(Object.entries(fields).map(([k, v]) => [fieldOfServerError(k), v]))
          setServer(mapped)
          const shown = Object.keys(mapped).filter((k) => META_FIELDS.includes(k) || (mode === 'builder' && /^(conditions|for_minutes|cooldown_minutes|max_age_minutes)/.test(k)))
          const rest = Object.entries(mapped).filter(([k]) => !shown.includes(k))
          setFormError(rest.length ? rest.map(([k, v]) => `${k}: ${v}`).join('; ') : shown.length ? 'Some fields need attention.' : errorMessage(e))
        },
      },
    )
  }

  const reload = async () => {
    await onReload?.()
    setConflict(false)
    setFormError(undefined)
    setDirty(false)
  }

  const blocker = useBlocker({
    shouldBlockFn: ({ current, next }) => dirty && current.pathname !== next.pathname,
    enableBeforeUnload: () => dirty,
    withResolver: true,
  })

  const definitionChanged = React.useMemo(() => {
    if (!rule || !definition) return false
    const now = JSON.stringify(normalizeDef(definition))
    // The stored form, and the same read back through the builder (which writes the server's defaults out).
    return now !== JSON.stringify(normalizeDef(rule.definition)) && now !== JSON.stringify(normalizeDef(toDefinition(fromDefinition(rule.definition), metrics.data).value))
  }, [rule, definition, metrics.data])
  const names = (locations ?? []).filter((l) => meta.locations.includes(l.slug)).map((l) => l.name)
  const sentence = mode === 'builder' ? summarize(draft, { metrics: metrics.data, locations: meta.locations.length ? names : [] }) : parsed.value ? summarize(fromDefinition(parsed.value), { metrics: metrics.data, locations: meta.locations.length ? names : [] }) : undefined
  const readOnly = !manage

  return (
    <form
      noValidate
      autoComplete="off"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
      className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_minmax(320px,400px)] lg:items-start"
    >
      <div className="flex min-w-0 flex-col gap-6">
        {readOnly && <Notice>You can see this rule. Changing it needs the permission to manage rules.</Notice>}
        <OwnThresholds />

        <Card className="flex flex-col gap-4 p-4 sm:p-5">
          <h2 className="text-section text-primary">Rule</h2>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Name" required error={metaError('name')}>
              {(p) => (
                <Input
                  {...p}
                  value={meta.name}
                  disabled={readOnly}
                  placeholder="Rain soon"
                  onChange={(e) => setM({ name: e.target.value, ...(slugTouched ? {} : { slug: slugify(e.target.value) }) })}
                />
              )}
            </Field>
            <Field label="Slug" error={metaError('slug')} hint="Names the rule in events and in the API.">
              {(p) => (
                <Input
                  {...p}
                  value={meta.slug}
                  disabled={readOnly}
                  className="font-mono"
                  placeholder="rain-soon"
                  onChange={(e) => {
                    setSlugTouched(true)
                    setM({ slug: e.target.value })
                  }}
                />
              )}
            </Field>
          </div>
          <Field label="Description" error={metaError('description')}>
            {(p) => <Textarea {...p} minRows={2} value={meta.description} disabled={readOnly} onChange={(e) => setM({ description: e.target.value })} placeholder="Why this rule exists" />}
          </Field>
          <div>
            <p className="mb-1.5 text-label text-secondary">Locations</p>
            <Toggles label="Locations" options={(locations ?? []).map((l) => ({ value: l.slug, label: l.name }))} value={meta.locations} onChange={(v) => setM({ locations: v })} disabled={readOnly} />
            <p className={metaError('locations') ? 'mt-1.5 text-meta font-normal text-danger-fg' : 'mt-1.5 text-meta font-normal text-muted'}>
              {metaError('locations') ?? (meta.locations.length ? `Watches ${meta.locations.length} location${meta.locations.length === 1 ? '' : 's'}.` : 'None chosen: watches every saved location, including ones added later.')}
            </p>
          </div>
        </Card>

        <Card className="flex flex-col gap-4 p-4 sm:p-5">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h2 className="text-section text-primary">Conditions</h2>
            <Segmented
              label="Editor"
              size="sm"
              value={mode}
              onValueChange={(m) => (m === 'json' ? toJson() : toBuilder())}
              options={[
                { value: 'builder', label: 'Builder', icon: <ListChecks /> },
                { value: 'json', label: 'JSON', icon: <Braces /> },
              ]}
            />
          </div>
          {mode === 'builder' ? (
            <>
              <Field label="Trigger when" className="sm:max-w-72">
                {(p) => (
                  <NativeSelect {...p} value={draft.match} disabled={readOnly} onChange={(e) => setD((d) => ({ ...d, match: e.target.value as 'all' | 'any' }))}>
                    <option value="all">All conditions hold</option>
                    <option value="any">Any condition holds</option>
                  </NativeSelect>
                )}
              </Field>
              {errors.conditions && <Notice tone="danger">{errors.conditions}</Notice>}
              <div className="flex flex-col gap-3">
                {draft.conditions.map((c, i) => (
                  <ConditionEditor
                    key={i}
                    index={i}
                    condition={c}
                    errors={errors}
                    metrics={metrics.data}
                    units={prefs?.units}
                    readOnly={readOnly}
                    onChange={(next) => setD((d) => ({ ...d, conditions: d.conditions.map((x, j) => (j === i ? next : x)) }))}
                    onRemove={draft.conditions.length > 1 && !readOnly ? () => setD((d) => ({ ...d, conditions: d.conditions.filter((_, j) => j !== i) })) : undefined}
                  />
                ))}
              </div>
              {!readOnly && (
                <Button
                  size="sm"
                  className="self-start"
                  disabled={draft.conditions.length >= MAX_CONDITIONS}
                  onClick={() => setD((d) => ({ ...d, conditions: [...d.conditions, newCondition(d.conditions.at(-1)?.source === 'alerts' ? 'forecast' : (d.conditions.at(-1)?.source ?? 'forecast'))] }))}
                >
                  <Plus aria-hidden="true" /> Add condition
                </Button>
              )}
              <div className="grid gap-4 border-t border-subtle pt-4 sm:grid-cols-3">
                <Field label="Hold for (minutes)" error={errors.for_minutes} hint="Must hold this long before it triggers. 0: at once.">
                  {(p) => <Input {...p} inputMode="numeric" disabled={readOnly} value={draft.forMinutes} placeholder="0" className="tabular" onChange={(e) => setD((d) => ({ ...d, forMinutes: e.target.value }))} />}
                </Field>
                <Field label="Cooldown (minutes)" error={errors.cooldown_minutes} hint="After it resolves, wait this long before triggering again.">
                  {(p) => <Input {...p} inputMode="numeric" disabled={readOnly} value={draft.cooldownMinutes} placeholder="0" className="tabular" onChange={(e) => setD((d) => ({ ...d, cooldownMinutes: e.target.value }))} />}
                </Field>
                <Field label="Oldest data (minutes)" error={errors.max_age_minutes} hint="Older readings count as unknown. 0: the default for the source.">
                  {(p) => <Input {...p} inputMode="numeric" disabled={readOnly} value={draft.maxAgeMinutes} placeholder="0" className="tabular" onChange={(e) => setD((d) => ({ ...d, maxAgeMinutes: e.target.value }))} />}
                </Field>
              </div>
            </>
          ) : (
            <>
              <p className="text-meta font-normal text-muted">
                The definition as the API stores it: <code className="font-mono">match</code>, <code className="font-mono">conditions</code>, and the optional <code className="font-mono">for_minutes</code>,{' '}
                <code className="font-mono">cooldown_minutes</code> and <code className="font-mono">max_age_minutes</code>. Values without a <code className="font-mono">unit</code> are in the canonical unit.
              </p>
              <div className="max-h-[32rem] overflow-hidden rounded-md border border-default">
                <CodeEditor
                  label="Definition JSON"
                  language="json"
                  value={json}
                  readOnly={readOnly}
                  onChange={(t) => {
                    touch()
                    setJson(t)
                    setJsonError(undefined)
                    setServer((s) => Object.fromEntries(Object.entries(s).filter(([k]) => META_FIELDS.includes(k))))
                  }}
                />
              </div>
              {(jsonError ?? (showErrors ? parsed.error : undefined)) && <Notice tone="danger">{jsonError ?? parsed.error}</Notice>}
              {Object.entries(server).filter(([k]) => !META_FIELDS.includes(k)).length > 0 && (
                <Notice tone="danger">
                  <ul className="list-disc pl-4">
                    {Object.entries(server)
                      .filter(([k]) => !META_FIELDS.includes(k))
                      .map(([k, v]) => (
                        <li key={k}>
                          <code className="font-mono">{k}</code>: {v}
                        </li>
                      ))}
                  </ul>
                </Notice>
              )}
            </>
          )}
        </Card>

        <Card className="flex flex-col gap-4 p-4 sm:p-5">
          <h2 className="text-section text-primary">When it triggers</h2>
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Severity" error={metaError('severity')} hint="Tells the receivers of events how much it matters. It is your label, not an official warning level.">
              {(p) => (
                <NativeSelect {...p} value={meta.severity} disabled={readOnly} onChange={(e) => setM({ severity: e.target.value as Rule['severity'] })}>
                  {RULE_SEVERITIES.map((s) => (
                    <option key={s.value} value={s.value}>
                      {s.label}
                    </option>
                  ))}
                </NativeSelect>
              )}
            </Field>
          </div>
          <div className="flex items-start gap-3">
            <Checkbox id={`${uid}-publish`} aria-describedby={`${uid}-publish-hint`} checked={meta.publish} disabled={readOnly} onCheckedChange={(v) => setM({ publish: v === true })} className="mt-0.5" />
            <div>
              <label htmlFor={`${uid}-publish`} className="text-item text-primary">
                Publish events
              </label>
              <p id={`${uid}-publish-hint`} className="text-meta font-normal text-muted">
                Send an event to Pulse and to webhooks each time it triggers or resolves at a location. Off: the state is only kept here. Set up delivery in{' '}
                <Link to="/integrations" className="text-accent-fg underline decoration-accent/40 underline-offset-2 hover:decoration-accent">
                  MCP &amp; Events
                </Link>
                .
              </p>
            </div>
          </div>
          <div className="flex items-start gap-3">
            <Switch id={`${uid}-enabled`} aria-describedby={`${uid}-enabled-hint`} checked={meta.enabled} disabled={readOnly} onCheckedChange={(v) => setM({ enabled: v })} className="mt-0.5" />
            <div>
              <label htmlFor={`${uid}-enabled`} className="text-item text-primary">
                On
              </label>
              <p id={`${uid}-enabled-hint`} className="text-meta font-normal text-muted">
                Off: the rule is kept but not evaluated.
              </p>
            </div>
          </div>
        </Card>
      </div>

      <aside className="flex min-w-0 flex-col gap-4 lg:sticky lg:top-4">
        <Card className="flex flex-col gap-2 p-4">
          <h2 className="text-section text-primary">In words</h2>
          <p className="text-[13px] leading-5 text-secondary" aria-live="polite">
            {sentence ?? <span className="text-muted">The JSON cannot be read yet.</span>}
          </p>
          {Object.keys(clientErrors).length > 0 && !showErrors && <p className="text-meta font-normal text-muted">Some values are still missing.</p>}
        </Card>
        <Card className="p-4">
          <TestPanel
            definition={definition}
            locations={meta.locations}
            metrics={metrics.data}
            blocked={mode === 'json' ? (parsed.error ? 'Fix the JSON to test it.' : undefined) : Object.keys(clientErrors).length ? 'Fill in every condition to test it.' : undefined}
          />
        </Card>
        {!readOnly && (
          <Card className="flex flex-col gap-3 p-4">
            {definitionChanged && <Notice tone="warning">The conditions changed. Saving starts this rule afresh at every location: current states, pending timers and cooldowns are dropped.</Notice>}
            {formError && (
              <Notice tone="danger" className="flex flex-wrap items-center justify-between gap-2">
                <span>{formError}</span>
                {conflict && onReload && (
                  <Button size="sm" onClick={() => void reload()}>
                    Reload
                  </Button>
                )}
              </Notice>
            )}
            <div className="flex flex-wrap justify-end gap-2">
              <Button asChild>
                <Link to="/rules">Cancel</Link>
              </Button>
              <Button type="submit" variant="primary" disabled={save.isPending || conflict}>
                {save.isPending ? 'Saving…' : rule ? 'Save rule' : 'Add rule'}
              </Button>
            </div>
          </Card>
        )}
      </aside>

      {blocker.status === 'blocked' && (
        <ConfirmDialog
          open
          onOpenChange={(o) => !o && blocker.reset()}
          tone="danger"
          title="Leave without saving?"
          description="Your changes to this rule have not been saved."
          confirmLabel="Leave"
          onConfirm={() => blocker.proceed()}
        />
      )}
    </form>
  )
}

/** normalizeDef drops what the server fills in, so an unchanged definition compares equal. */
function normalizeDef(d: RuleDefinition) {
  return { ...d, match: d.match || 'all', conditions: (d.conditions ?? []).map((c) => Object.fromEntries(Object.entries(c).filter(([, v]) => v !== undefined && v !== null && v !== 0 && v !== '' && !(Array.isArray(v) && !v.length)))) }
}

const slugify = (s: string) =>
  s
    .normalize('NFKD')
    .replace(/[\u0300-\u036f]/g, '')
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+|-+$/g, '')
    .slice(0, 64)
