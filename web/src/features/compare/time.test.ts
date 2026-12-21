import { describe, expect, it } from 'vitest'
import { zonedTime } from './time'

describe('zonedTime', () => {
  it('converts a local hour to the instant', () => {
    expect(new Date(zonedTime('2026-12-22', 15, 'Europe/Vilnius')).toISOString()).toBe('2026-12-22T13:00:00.000Z')
    expect(new Date(zonedTime('2026-07-01', 15, 'Europe/Vilnius')).toISOString()).toBe('2026-07-01T12:00:00.000Z')
    expect(new Date(zonedTime('2026-07-01', 0, 'America/New_York')).toISOString()).toBe('2026-07-01T04:00:00.000Z')
    expect(new Date(zonedTime('2026-07-01', 9, 'UTC')).toISOString()).toBe('2026-07-01T09:00:00.000Z')
  })
})
