import { createFileRoute } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { LinesField, SectionForm, SwitchField, type Parsed } from '@/features/settings/SectionForm'
import { SettingsPage, SettingsSection } from '@/features/settings/SettingsPage'
import { Checker, lines } from '@/features/settings/units'
import { api } from '@/lib/api/client'
import { networkSettingsVersionedQuery } from '@/lib/api/queries'
import type { NetworkSettings } from '@/lib/api/types'
import { requirePermission } from '@/lib/require'
import { useCan } from '@/lib/session'

export const Route = createFileRoute('/_app/settings/network')({ beforeLoad: requirePermission('settings:read'), component: Network })

type Values = { allowed_networks: string; allow_http: boolean }

const toDraft = (n: NetworkSettings): Values => ({ allowed_networks: (n.allowed_networks ?? []).join('\n'), allow_http: n.allow_http })

/** A range such as 10.0.0.0/8 or fd00::/8; the server checks it properly. */
const CIDR = /^[0-9a-fA-F:.]+\/\d{1,3}$/

function fromDraft(v: Values, base: NetworkSettings): Parsed<NetworkSettings> {
  const c = new Checker()
  const nets = lines(v.allowed_networks)
  const bad = nets.find((n) => !CIDR.test(n))
  c.check(!bad, 'allowed_networks', `${bad} is not a range such as 10.0.0.0/8`)
  return c.ok ? { value: { ...base, allowed_networks: nets, allow_http: v.allow_http } } : { errors: c.errors }
}

function Network() {
  const query = useQuery(networkSettingsVersionedQuery)
  const manage = useCan('settings:manage')
  return (
    <SettingsPage
      title="Network"
      description="Where Cirrus may connect: provider endpoints and webhooks. Private and loopback addresses are refused unless their range is allowed here, so a webhook cannot be pointed at your internal services."
    >
      <SectionForm
        noun="The network rules"
        query={query}
        queryKey={networkSettingsVersionedQuery.queryKey}
        invalidate={[['settings', 'network']]}
        toDraft={toDraft}
        fromDraft={fromDraft}
        put={(body, etag) => api.putVersioned('/settings/network', { body, ifMatch: etag })}
        readOnly={!manage}
      >
        {() => (
          <SettingsSection title="Outbound connections">
            <div className="flex flex-col gap-5">
              <LinesField
                name="allowed_networks"
                label="Allowed private networks"
                placeholder={'10.0.0.0/8\n192.168.1.0/24'}
                hint="One range per line, such as the network of a self-hosted Open-Meteo or a Home Assistant webhook. Empty: public addresses only."
              />
              <SwitchField
                name="allow_http"
                label="Allow plain http:// URLs"
                hint="Only on a network you trust: without TLS, webhook payloads and provider answers can be read and changed on the way."
              />
            </div>
          </SettingsSection>
        )}
      </SectionForm>
    </SettingsPage>
  )
}
