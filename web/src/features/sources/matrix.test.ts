import { describe, expect, it } from 'vitest'
import type { Job, Location, Provider, ProviderType } from '@/lib/api/types'
import { candidates, cellOf } from './matrix'

const loc = { id: 'loc1', country: 'LT', collect: true, collection: {}, sources: {}, bindings: [] } as unknown as Location
const lt = {
  type: 'meteo_lt',
  coverage: 'Lithuania',
  credentials: 'none',
  terms_acceptance: false,
  capabilities: [
    { capability: 'hourly_forecast', mode: 'native' },
    { capability: 'daily_forecast', mode: 'derived' },
  ],
} as unknown as ProviderType
const om = {
  type: 'open_meteo',
  coverage: 'Worldwide',
  credentials: 'optional',
  terms_acceptance: false,
  capabilities: [
    { capability: 'hourly_forecast', mode: 'native' },
    { capability: 'pollen', mode: 'separate', regional: 'Europe' },
  ],
} as unknown as ProviderType
const prov = (slug: string, type: string, extra: Partial<Provider> = {}) => ({ id: `p-${slug}`, slug, type, enabled: true, usable: true, health: 'ok', config: {}, ...extra }) as unknown as Provider
const job = (p: string, capability: string, extra: Partial<Job> = {}) => ({ provider_id: `p-${p}`, capability, location_id: 'loc1', scope: 'loc1', consecutive_failures: 0, ...extra }) as unknown as Job

describe('cellOf', () => {
  it('tells collecting, derived and unsupported apart', () => {
    const jobs = [job('lt', 'hourly_forecast')]
    expect(cellOf('hourly_forecast', lt, prov('lt', 'meteo_lt'), loc, jobs).state).toBe('collecting')
    expect(cellOf('daily_forecast', lt, prov('lt', 'meteo_lt'), loc, jobs).state).toBe('derived')
    expect(cellOf('pollen', lt, prov('lt', 'meteo_lt'), loc, jobs).state).toBe('unsupported')
  })
  it('marks providers outside their coverage', () => {
    expect(cellOf('hourly_forecast', lt, prov('lt', 'meteo_lt'), { ...loc, country: 'US' }, []).state).toBe('region')
    expect(cellOf('pollen', om, prov('om', 'open_meteo'), { ...loc, country: 'US' }, []).state).toBe('region')
    expect(cellOf('pollen', om, prov('om', 'open_meteo'), loc, []).state).toBe('supported')
  })
  it('explains unusable and failing providers', () => {
    expect(cellOf('hourly_forecast', om, prov('om', 'open_meteo', { usable: false, problem: 'API key missing' }), loc, []).reason).toBe('API key missing')
    expect(cellOf('hourly_forecast', lt, prov('lt', 'meteo_lt'), loc, [job('lt', 'hourly_forecast', { consecutive_failures: 2, last_error: 'timeout' })])).toMatchObject({ state: 'failing', reason: 'timeout' })
    expect(cellOf('hourly_forecast', om, prov('om', 'open_meteo', { enabled: false }), loc, []).state).toBe('off')
    expect(cellOf('hourly_forecast', om, prov('om', 'open_meteo'), { ...loc, collection: { om: ['pollen'] } }, []).state).toBe('off')
  })
  it('lists candidates for a priority order', () => {
    const ps = [prov('lt', 'meteo_lt'), prov('om', 'open_meteo'), prov('off', 'open_meteo', { enabled: false })]
    expect(candidates('hourly_forecast', [lt, om], ps, loc, [job('lt', 'hourly_forecast')]).map((p) => p.slug)).toEqual(['lt', 'om'])
  })
})
