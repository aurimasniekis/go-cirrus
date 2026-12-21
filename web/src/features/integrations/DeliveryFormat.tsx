import { useQuery } from '@tanstack/react-query'
import { CodeBlock } from '@/components/ui/code-block'
import { useLocations } from '@/features/weather/hooks'
import { pulseSettingsVersionedQuery } from '@/lib/api/queries'
import { DELIVERY_HEADERS, exampleDelivery } from './helpers'
import { Code } from './parts'

/** DeliveryFormat shows what a receiver gets: the headers, how to check the signature and an example body with demo data. */
export function DeliveryFormat() {
  const pulse = useQuery(pulseSettingsVersionedQuery)
  const { primary } = useLocations()
  const body = JSON.stringify(exampleDelivery(pulse.data?.data.prefix, primary?.slug), null, 2)
  const headers = DELIVERY_HEADERS.map(([k, v]) => `${k}: ${v}`).join('\n')
  return (
    <div className="flex flex-col gap-4">
      <p className="max-w-prose text-[13px] leading-5 text-muted">
        Each delivery is a <Code>POST</Code> of a CloudEvents envelope. Check <Code>Cirrus-Signature</Code>: the hex is the HMAC-SHA256 of <Code>&lt;t&gt;.&lt;body&gt;</Code> with the
        webhook&apos;s secret. Reject timestamps older than about five minutes. Any 2xx answer counts as delivered; anything else is retried with backoff.
      </p>
      <CodeBlock caption="Headers" code={headers} copyLabel="Copy headers" />
      <CodeBlock caption="Example body (demo data, not a real event)" code={body} copyLabel="Copy example" />
      <p className="text-meta font-normal text-muted">Values are in canonical units (°C, m/s, mm, cm, hPa, m); times are RFC 3339 UTC. Each event type is described in the Event catalogue.</p>
    </div>
  )
}
