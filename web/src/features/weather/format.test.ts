import { describe, expect, it } from 'vitest'
import { addDays, compass, daysBetween, formatClock, formatLocalDate, formatNumber, formatTemp, formatValue, isValue, localDate, metricLabel, MISSING } from './format'

describe('missing values', () => {
  it('writes unknown values as a dash, never as zero', () => {
    for (const v of [null, undefined, Number.NaN, Number.POSITIVE_INFINITY]) {
      expect(formatValue(v, 'mm')).toBe(MISSING)
      expect(formatTemp(v)).toBe(MISSING)
      expect(isValue(v)).toBe(false)
    }
  })

  it('keeps a measured zero', () => {
    expect(isValue(0)).toBe(true)
    expect(formatValue(0, 'mm')).toBe('0.0 mm')
    expect(formatValue(0, '%')).toBe('0%')
    expect(formatTemp(0)).toBe('0°')
  })
})

describe('units', () => {
  it('writes the unit symbol the API sent', () => {
    expect(formatValue(21.44, '°C')).toBe('21.4°C')
    expect(formatValue(70.6, '%')).toBe('71%')
    expect(formatValue(3.25, 'm/s')).toBe('3.3 m/s')
    expect(formatValue(12.04, 'km/h')).toBe('12.0 km/h')
    expect(formatValue(1013.4, 'hPa')).toBe('1013 hPa')
    expect(formatValue(29.921, 'inHg')).toBe('29.92 inHg')
    expect(formatValue(0.04, 'in')).toBe('0.04 in')
    expect(formatValue(70.2, '°F')).toBe('70.2°F')
  })

  it('writes negatives with a minus sign and never −0', () => {
    expect(formatValue(-3.21, '°C')).toBe('−3.2°C')
    expect(formatValue(-0.01, '°C')).toBe('0.0°C')
    expect(formatTemp(-0.4)).toBe('0°')
  })

  it('can leave the unit out and sign changes', () => {
    expect(formatValue(4.2, 'mm', { bare: true })).toBe('4.2')
    expect(formatNumber(0.4, '°C', { signed: true })).toBe('+0.4')
    expect(formatNumber(-0.4, '°C', { signed: true })).toBe('−0.4')
  })

  it('names wind directions', () => {
    expect(compass(0)).toBe('N')
    expect(compass(225)).toBe('SW')
    expect(compass(359)).toBe('N')
    expect(compass(null)).toBe(MISSING)
  })

  it('names metrics', () => {
    expect(metricLabel('precipitation_probability')).toBe('Rain probability')
    expect(metricLabel('some_new_metric')).toBe('Some new metric')
  })
})

describe('local times', () => {
  it('writes times in the location’s zone and format', () => {
    const t = '2026-03-12T12:30:00Z'
    expect(formatClock(t, 'Europe/Vilnius')).toBe('14:30')
    expect(formatClock(t, 'Europe/Vilnius', { time_format: '12h', date_format: 'iso' })).toBe('2:30 pm')
    expect(localDate('2026-03-12T23:30:00Z', 'Europe/Vilnius')).toBe('2026-03-13')
  })

  it('formats local dates', () => {
    expect(formatLocalDate('2026-03-12', { date_format: 'eu', time_format: '24h' })).toBe('12/03/2026')
    expect(formatLocalDate('2026-03-12', { date_format: 'us', time_format: '24h' })).toBe('03/12/2026')
    expect(formatLocalDate('2026-03-12')).toBe('2026-03-12')
  })

  it('counts days', () => {
    expect(addDays('2026-03-29', 1)).toBe('2026-03-30')
    expect(daysBetween('2026-03-01', '2026-03-31')).toBe(31)
  })
})
