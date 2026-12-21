/**
 * What each provider's licence and terms ask of the operator, summarised
 * from docs/data-licensing.md. The provider's own terms are what bind; this
 * is a reminder, not legal advice.
 */
export const LICENSING: Record<string, { headline: string; points: string[] }> = {
  meteo_lt: {
    headline: 'CC BY-SA 4.0, ShareAlike',
    points: [
      'Name LHMT wherever the data is shown; Cirrus attaches the attribution.',
      'Anything you publish that is derived from it (a public dashboard, webhooks to third parties, an exported dataset) must be shared under CC BY-SA 4.0. Mixing it with CC BY data in one published table makes the table ShareAlike.',
      'At most 180 requests a minute and 20,000 a day per IP address; exceeding them can get the address blocked.',
    ],
  },
  open_meteo: {
    headline: 'CC BY 4.0, non-commercial without a key',
    points: [
      'Storing and sharing are allowed with attribution, which Cirrus attaches.',
      'The free API is for non-commercial use only (under 10,000 calls a day). Commercial use needs an API key or a self-hosted instance; allow a private instance under Network.',
      'Current values are model estimates and history is reanalysis: Cirrus labels them so, never as measured.',
    ],
  },
  met_norway: {
    headline: 'NLOD 2.0 / CC BY 4.0, terms must be accepted',
    points: [
      'A person must read and accept the terms of service before Cirrus uses it; Cirrus records who and when.',
      'Requests must name a contact: set one under General before enabling it.',
      'Credit “MET Norway” wherever its data is shown; Cirrus attaches the attribution.',
    ],
  },
  meteoalarm: {
    headline: 'Re-use under MeteoAlarm’s terms',
    points: [
      'Keep the issuing service, the time of issue, a link to meteoalarm.org and the original text together with every warning, including in automations fed by Pulse or webhooks.',
      'Publish MeteoAlarm’s disclaimer: Cirrus shows it with warnings and returns it to MCP clients.',
      'Redistribute with an average delay under 5 minutes: keep event receivers healthy.',
    ],
  },
}

/** Capabilities whose sites (stations or places) can be refreshed from the provider. */
export const SITE_CAPABILITIES = ['weather_stations', 'places'] as const
