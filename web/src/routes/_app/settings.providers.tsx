import * as React from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { CloudSun, Ellipsis, ExternalLink, MapPinned, Pencil, Plug, Plus, Power, PowerOff, Trash2 } from 'lucide-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from '@/components/ui/dropdown-menu'
import { EmptyState, ErrorState, Skeleton } from '@/components/ui/feedback'
import { Notice } from '@/components/ui/notice'
import { RelativeTime } from '@/components/ui/time'
import { LICENSING, SITE_CAPABILITIES } from '@/features/providers/licensing'
import { ModeBadge, ProviderDialog } from '@/features/providers/ProviderDialog'
import { Meta, SettingsList, SettingsPage, SettingsRow, SettingsSection } from '@/features/settings/SettingsPage'
import { capabilityLabel } from '@/features/weather/format'
import { HealthBadge } from '@/features/weather/status'
import { announce } from '@/lib/announce'
import { api, errorMessage, type Versioned } from '@/lib/api/client'
import { providerQuery, providersQuery, providerTypesQuery } from '@/lib/api/queries'
import type { Provider, ProviderType } from '@/lib/api/types'
import { formatCount } from '@/lib/format'
import { useAppMutation } from '@/lib/mutation'
import { requirePermission } from '@/lib/require'
import { useCan } from '@/lib/session'

export const Route = createFileRoute('/_app/settings/providers')({ beforeLoad: requirePermission('weather:read'), component: Providers })

type Open = { kind: 'create' } | { kind: 'edit'; provider: Versioned<Provider> } | { kind: 'delete'; provider: Provider }

const CREDENTIALS: Record<ProviderType['credentials'], string> = { none: 'No key', optional: 'Key optional', required: 'Key required' }

function Providers() {
  const q = useQuery(providersQuery)
  const types = useQuery(providerTypesQuery)
  const manage = useCan('providers:manage')
  const qc = useQueryClient()
  const [open, setOpen] = React.useState<Open>()
  const [checks, setChecks] = React.useState<Record<string, { ok: boolean; message?: string }>>({})
  const close = () => setOpen(undefined)
  const typeOf = (p: Provider) => types.data?.find((t) => t.type === p.type)

  /** Loads the current version first: a change names the version it is based on. */
  const edit = async (p: Provider) => {
    try {
      setOpen({ kind: 'edit', provider: await qc.fetchQuery({ ...providerQuery(p.id), staleTime: 0 }) })
    } catch (e) {
      announce(errorMessage(e), 'error')
    }
  }

  const check = useAppMutation({
    mutationFn: (p: Provider) => api.post('/providers/{id}/check', { path: { id: p.id } }),
    invalidate: [['providers']],
    silentErrors: true,
    onSuccess: (r, p) => setChecks((c) => ({ ...c, [p.id]: r })),
  })
  const refresh = useAppMutation({
    mutationFn: (p: Provider) => api.post('/providers/{id}/sites/refresh', { path: { id: p.id } }),
    invalidate: [['providers']],
    success: (r, p) => `${p.name}: ${formatCount(r.sites)} stations and places are known.`,
  })
  const setEnabled = useAppMutation({
    mutationFn: async ({ p, enabled }: { p: Provider; enabled: boolean }) => {
      const { data: cur, etag } = await api.getVersioned('/providers/{id}', { path: { id: p.id } })
      return api.put('/providers/{id}', { path: { id: p.id }, ifMatch: etag, body: { type: cur.type, name: cur.name, slug: cur.slug, config: cur.config, enabled } })
    },
    invalidate: [['providers'], ['weather'], ['jobs']],
    success: (r) => (r.enabled ? `${r.name} is enabled.` : `${r.name} is disabled; its data is kept.`),
  })
  const remove = useAppMutation({
    mutationFn: (p: Provider) => api.delete('/providers/{id}', { path: { id: p.id } }),
    invalidate: [['providers'], ['weather'], ['jobs']],
    success: (_, p) => `${p.name} was removed.`,
  })

  const add = manage && types.data && (
    <Button variant="primary" onClick={() => setOpen({ kind: 'create' })}>
      <Plus aria-hidden="true" /> Add provider
    </Button>
  )

  return (
    <SettingsPage title="Weather Providers" description="Where Cirrus gets its weather. Each provider has its own licence and terms; Cirrus attaches its attribution to everything that uses its data." actions={add}>
      <SettingsSection title="Providers" bare>
        {q.isPending && <Skeleton className="h-40" />}
        {q.isError && <ErrorState title="The providers could not be loaded" error={q.error} onRetry={() => void q.refetch()} />}
        {q.data && q.data.length === 0 && <EmptyState icon={CloudSun} title="No providers yet" description="Add one to start collecting weather." action={add} />}
        {q.data && q.data.length > 0 && (
          <SettingsList label="Providers">
            {q.data.map((p) => {
              const t = typeOf(p)
              const result = checks[p.id]
              const sites = t?.capabilities?.some((c) => (SITE_CAPABILITIES as readonly string[]).includes(c.capability))
              return (
                <SettingsRow key={p.id} className="sm:items-start">
                  <div className="min-w-0 flex-1">
                    <div className="flex flex-wrap items-center gap-2">
                      {manage ? (
                        <button type="button" onClick={() => void edit(p)} className="truncate rounded-xs text-[14px] font-medium text-primary hover:underline">
                          {p.name}
                        </button>
                      ) : (
                        <span className="truncate text-[14px] font-medium text-primary">{p.name}</span>
                      )}
                      {p.enabled ? <HealthBadge health={p.health} /> : <Badge tone="neutral">Disabled</Badge>}
                      {p.enabled && !p.usable && <Badge tone="danger">Not usable</Badge>}
                    </div>
                    <Meta
                      items={[
                        <span key="slug" className="font-mono">
                          {p.slug}
                        </span>,
                        t?.name ?? p.type,
                        p.last_success_at ? (
                          <>
                            last success <RelativeTime value={p.last_success_at} />
                          </>
                        ) : (
                          'no success yet'
                        ),
                        p.consecutive_failures > 0 && <span className="text-danger-fg">{p.consecutive_failures} failures in a row</span>,
                        p.has_api_key && <span className="font-mono">key •••• {p.api_key_hint}</span>,
                        p.terms_accepted_at && `terms accepted by ${p.terms_accepted_by || 'unknown'}`,
                      ]}
                    />
                    {p.enabled && !p.usable && p.problem && (
                      <p className="mt-1.5 text-meta font-normal text-danger-fg">
                        Cannot be used: {p.problem}.
                        {manage && t?.terms_acceptance && !p.terms_accepted_at && (
                          <>
                            {' '}
                            <button type="button" className="text-accent-fg underline decoration-accent/40 underline-offset-2 hover:decoration-accent" onClick={() => void edit(p)}>
                              Review the terms
                            </button>
                          </>
                        )}
                      </p>
                    )}
                    {p.last_error && (
                      <p className="mt-1.5 text-meta font-normal break-words text-secondary">
                        <span className="text-warning-fg">Last error</span>
                        {p.last_error_at && (
                          <>
                            {' '}
                            (<RelativeTime value={p.last_error_at} />)
                          </>
                        )}
                        : {p.last_error}
                      </p>
                    )}
                    {result && (
                      <Notice tone={result.ok ? 'success' : 'danger'} className="mt-2">
                        {result.ok ? `Reachable${result.message ? `: ${result.message}` : '.'}` : `Check failed: ${result.message ?? 'no answer'}`}
                      </Notice>
                    )}
                  </div>
                  {manage && (
                    <div className="flex shrink-0 items-center gap-1">
                      <Button size="sm" disabled={check.isPending && check.variables?.id === p.id} onClick={() => check.mutate(p, { onError: (e) => setChecks((c) => ({ ...c, [p.id]: { ok: false, message: errorMessage(e) } })) })}>
                        <Plug aria-hidden="true" /> {check.isPending && check.variables?.id === p.id ? 'Checking…' : 'Check'}
                      </Button>
                      <DropdownMenu>
                        <DropdownMenuTrigger asChild>
                          <Button variant="ghost" size="icon-sm" aria-label={`Actions for ${p.name}`}>
                            <Ellipsis aria-hidden="true" />
                          </Button>
                        </DropdownMenuTrigger>
                        <DropdownMenuContent align="end">
                          <DropdownMenuItem onSelect={() => void edit(p)}>
                            <Pencil /> Change
                          </DropdownMenuItem>
                          {sites && (
                            <DropdownMenuItem disabled={!p.usable} onSelect={() => refresh.mutate(p)}>
                              <MapPinned /> Refresh stations and places
                            </DropdownMenuItem>
                          )}
                          {p.enabled ? (
                            <DropdownMenuItem onSelect={() => setEnabled.mutate({ p, enabled: false })}>
                              <PowerOff /> Disable
                            </DropdownMenuItem>
                          ) : (
                            <DropdownMenuItem onSelect={() => setEnabled.mutate({ p, enabled: true })}>
                              <Power /> Enable
                            </DropdownMenuItem>
                          )}
                          <DropdownMenuSeparator />
                          <DropdownMenuItem destructive onSelect={() => setOpen({ kind: 'delete', provider: p })}>
                            <Trash2 /> Remove
                          </DropdownMenuItem>
                        </DropdownMenuContent>
                      </DropdownMenu>
                    </div>
                  )}
                </SettingsRow>
              )
            })}
          </SettingsList>
        )}
      </SettingsSection>

      <SettingsSection title="Available providers" description="The kinds of provider this version of Cirrus supports, with what each offers and what its licence asks of you. This is a summary, not legal advice: the provider's own terms bind." bare>
        {types.isError && <ErrorState title="The provider types could not be loaded" error={types.error} onRetry={() => void types.refetch()} />}
        {types.isPending && <Skeleton className="h-40" />}
        <div className="flex flex-col gap-3">
          {types.data?.map((t) => (
            <TypeCard key={t.type} type={t} instances={(q.data ?? []).filter((p) => p.type === t.type).length} />
          ))}
        </div>
      </SettingsSection>

      {open?.kind === 'create' && types.data && <ProviderDialog types={types.data} onClose={close} />}
      {open?.kind === 'edit' && types.data && <ProviderDialog provider={open.provider} types={types.data} onClose={close} />}
      {open?.kind === 'delete' && (
        <ConfirmDialog
          open
          onOpenChange={close}
          tone="danger"
          title={`Remove ${open.provider.name}?`}
          description={`Cirrus stops asking it for weather. What it collected stays, labelled with the slug ${open.provider.slug}; a provider added later with the same slug carries it on.`}
          confirmLabel="Remove provider"
          onConfirm={() => remove.mutateAsync(open.provider)}
        />
      )}
    </SettingsPage>
  )
}

/** TypeCard describes one kind of provider: what it offers, where, and on what terms. */
function TypeCard({ type: t, instances }: { type: ProviderType; instances: number }) {
  const licence = LICENSING[t.type]
  return (
    <article aria-labelledby={`type-${t.type}`} className="rounded-lg border border-subtle bg-surface px-4 py-3.5">
      <div className="flex flex-wrap items-center gap-2">
        <h3 id={`type-${t.type}`} className="text-[14px] font-medium text-primary">
          {t.name}
        </h3>
        <Badge tone={t.credentials === 'required' ? 'warning' : 'neutral'}>{CREDENTIALS[t.credentials]}</Badge>
        {t.terms_acceptance && <Badge tone="warning">Terms must be accepted</Badge>}
        {instances > 0 && <Badge tone="accent">{instances === 1 ? 'In use' : `${instances} instances`}</Badge>}
      </div>
      <p className="mt-1 text-[13px] text-secondary">{t.description}</p>
      <Meta
        items={[
          t.coverage,
          <a key="licence" href={t.license_url || t.terms_url} target="_blank" rel="noreferrer" className="inline-flex min-h-6 items-center text-accent-fg hover:underline">
            {t.license}
          </a>,
          <ExtLink key="web" href={t.website}>
            Website
          </ExtLink>,
          t.docs_url && (
            <ExtLink key="docs" href={t.docs_url}>
              API docs
            </ExtLink>
          ),
          t.terms_url && (
            <ExtLink key="terms" href={t.terms_url}>
              Terms
            </ExtLink>
          ),
        ]}
      />
      <ul aria-label={`What ${t.name} offers`} className="mt-2.5 flex flex-wrap gap-x-4 gap-y-1.5">
        {(t.capabilities ?? []).map((c) => (
          <li key={c.capability} className="flex items-center gap-1.5 text-[12.5px] text-primary" title={c.notes}>
            {capabilityLabel(c.capability)}
            <ModeBadge spec={c} />
          </li>
        ))}
      </ul>
      <details className="group mt-2.5">
        <summary className="cursor-pointer text-meta text-accent-fg select-none hover:underline">Licence, usage and attribution</summary>
        <div className="mt-2 flex flex-col gap-2 text-meta font-normal text-secondary">
          {licence && (
            <div>
              <p className="font-medium text-primary">{licence.headline}</p>
              <ul className="mt-0.5 list-disc space-y-0.5 pl-4">
                {licence.points.map((x) => (
                  <li key={x}>{x}</li>
                ))}
              </ul>
            </div>
          )}
          <p>
            <span className="text-primary">Usage: </span>
            {t.usage}
          </p>
          <p>
            <span className="text-primary">Attribution shown with its data: </span>“{t.attribution}”
          </p>
          {t.notice && (
            <p>
              <span className="text-primary">Disclaimer shown with its data: </span>
              {t.notice}
            </p>
          )}
          {!!t.models?.length && (
            <p>
              <span className="text-primary">Models: </span>
              <span className="font-mono">{t.models.join(', ')}</span>
            </p>
          )}
        </div>
      </details>
    </article>
  )
}

function ExtLink({ href, children }: { href: string; children: React.ReactNode }) {
  return (
    <a href={href} target="_blank" rel="noreferrer" className="inline-flex min-h-6 items-center gap-0.5 text-accent-fg hover:underline">
      {children}
      <ExternalLink aria-hidden="true" className="size-3" />
    </a>
  )
}

