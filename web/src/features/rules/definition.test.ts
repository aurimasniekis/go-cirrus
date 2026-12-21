import { describe, expect, it } from 'vitest'
import type { MetricInfo, RuleDefinition } from '@/lib/api/types'
import { fieldOfServerError, fromDefinition, minutesWords, newCondition, newDefinition, preferredUnit, summarize, toDefinition, unitsFor, type DefinitionDraft } from './definition'

const metrics: MetricInfo[] = [
  { key: 'temperature', kind: 'instant', quantity: 'temperature', scope: 'point', name: 'Temperature' },
  { key: 'precipitation', kind: 'accumulation', quantity: 'precipitation', scope: 'point', name: 'Precipitation' },
  { key: 'precipitation_probability', kind: 'probability', quantity: 'percent', scope: 'point', name: 'Precipitation probability' },
  { key: 'wind_gust', kind: 'extreme', quantity: 'speed', scope: 'point', name: 'Wind gust' },
  { key: 'wind_gust_max', kind: 'extreme', quantity: 'speed', scope: 'daily', name: 'Max wind gust' },
  { key: 'temperature_min', kind: 'extreme', quantity: 'temperature', scope: 'daily', name: 'Min temperature' },
  { key: 'pm2_5', kind: 'instant', quantity: 'concentration', scope: 'air', name: 'PM2.5' },
]

const draft = (o: Partial<DefinitionDraft> = {}): DefinitionDraft => ({ ...newDefinition(), cooldownMinutes: '', ...o })

describe('toDefinition', () => {
  it('writes a forecast condition with its window and aggregation, leaving out the rest', () => {
    const { value, errors } = toDefinition(draft({ conditions: [newCondition('forecast', { metric: 'precipitation_probability', value: '70', windowHours: '2' })] }), metrics)
    expect(errors).toEqual({})
    expect(value).toEqual({ match: 'all', conditions: [{ source: 'forecast', metric: 'precipitation_probability', operator: 'gte', value: 70, aggregation: 'max', window_hours: 2 }] })
  })

  it('keeps value2 only for between and outside', () => {
    const between = toDefinition(draft({ conditions: [newCondition('current', { metric: 'temperature', operator: 'between', value: '-5', value2: '5' })] }), metrics)
    expect(between.value.conditions?.[0]).toEqual({ source: 'current', metric: 'temperature', operator: 'between', value: -5, value2: 5 })
    const gt = toDefinition(draft({ conditions: [newCondition('current', { metric: 'temperature', operator: 'gt', value: '25', value2: '30' })] }), metrics)
    expect(gt.value.conditions?.[0]).not.toHaveProperty('value2')
  })

  it('refuses an upper bound below the lower one', () => {
    const { errors } = toDefinition(draft({ conditions: [newCondition('current', { metric: 'temperature', operator: 'outside', value: '5', value2: '1' })] }), metrics)
    expect(errors['conditions[0].value2']).toBeTruthy()
  })

  it('leaves out a zero threshold, as the server does, but needs one typed', () => {
    const zero = toDefinition(draft({ conditions: [newCondition('current', { metric: 'temperature', operator: 'lt', value: '0' })] }), metrics)
    expect(zero.errors).toEqual({})
    expect(zero.value.conditions?.[0]).toEqual({ source: 'current', metric: 'temperature', operator: 'lt' })
    const empty = toDefinition(draft({ conditions: [newCondition('current', { metric: 'temperature', value: '' })] }), metrics)
    expect(empty.errors['conditions[0].value']).toBe('Enter a value')
  })

  it('parses decimals with a comma and a typographic minus', () => {
    const { value } = toDefinition(draft({ conditions: [newCondition('current', { metric: 'temperature', operator: 'lt', value: '−2,5' })] }), metrics)
    expect(value.conditions?.[0]?.value).toBe(-2.5)
  })

  it('omits the unit when it is canonical and keeps another', () => {
    const c = toDefinition(draft({ conditions: [newCondition('current', { metric: 'temperature', value: '20', unit: 'celsius' })] }), metrics)
    expect(c.value.conditions?.[0]).not.toHaveProperty('unit')
    const f = toDefinition(draft({ conditions: [newCondition('forecast', { metric: 'wind_gust', value: '50', unit: 'kmh' })] }), metrics)
    expect(f.value.conditions?.[0]?.unit).toBe('kmh')
    const bad = toDefinition(draft({ conditions: [newCondition('current', { metric: 'temperature', value: '20', unit: 'kmh' })] }), metrics)
    expect(bad.errors['conditions[0].unit']).toBeTruthy()
  })

  it('writes the day only for daily conditions, and today as nothing', () => {
    const tomorrow = toDefinition(draft({ conditions: [newCondition('daily', { metric: 'wind_gust_max', value: '20', dayOffset: '1' })] }), metrics)
    expect(tomorrow.value.conditions?.[0]).toEqual({ source: 'daily', metric: 'wind_gust_max', operator: 'gte', value: 20, day_offset: 1 })
    const today = toDefinition(draft({ conditions: [newCondition('daily', { metric: 'temperature_min', operator: 'lt', value: '-10', dayOffset: '0' })] }), metrics)
    expect(today.value.conditions?.[0]).not.toHaveProperty('day_offset')
    expect(today.value.conditions?.[0]).not.toHaveProperty('window_hours')
    expect(today.value.conditions?.[0]).not.toHaveProperty('aggregation')
    const late = toDefinition(draft({ conditions: [newCondition('daily', { metric: 'temperature_min', value: '1', dayOffset: '12' })] }), metrics)
    expect(late.errors['conditions[0].day_offset']).toBeTruthy()
  })

  it('allows sum only for accumulations', () => {
    const ok = toDefinition(draft({ conditions: [newCondition('forecast', { metric: 'precipitation', aggregation: 'sum', value: '10' })] }), metrics)
    expect(ok.errors).toEqual({})
    const bad = toDefinition(draft({ conditions: [newCondition('forecast', { metric: 'temperature', aggregation: 'sum', value: '10' })] }), metrics)
    expect(bad.errors['conditions[0].aggregation']).toBeTruthy()
  })

  it('checks the metric belongs to the source', () => {
    expect(toDefinition(draft({ conditions: [newCondition('daily', { metric: 'temperature', value: '1' })] }), metrics).errors['conditions[0].metric']).toBeTruthy()
    expect(toDefinition(draft({ conditions: [newCondition('forecast', { metric: 'pm2_5', value: '1' })] }), metrics).errors['conditions[0].metric']).toBeTruthy()
    expect(toDefinition(draft({ conditions: [newCondition('current', { metric: 'pm2_5', value: '25' })] }), metrics).errors).toEqual({})
  })

  it('writes weather-condition tests instead of a metric', () => {
    const { value, errors } = toDefinition(draft({ conditions: [newCondition('forecast', { test: 'condition', conditions: ['thunderstorm', 'hail'], windowHours: '6', value: '3' })] }), metrics)
    expect(errors).toEqual({})
    expect(value.conditions?.[0]).toEqual({ source: 'forecast', conditions: ['thunderstorm', 'hail'], window_hours: 6 })
    const none = toDefinition(draft({ conditions: [newCondition('current', { test: 'condition', conditions: [] })] }), metrics)
    expect(none.errors['conditions[0].conditions']).toBeTruthy()
  })

  it('writes alert conditions with their severity and types only', () => {
    const { value } = toDefinition(draft({ conditions: [newCondition('alerts', { minSeverity: 'severe', alertTypes: ['wind', 'wind', ' '], value: '5' })] }), metrics)
    expect(value.conditions?.[0]).toEqual({ source: 'alerts', min_severity: 'severe', alert_types: ['wind'] })
  })

  it('writes timing only when set, and checks its bounds', () => {
    const { value } = toDefinition(draft({ match: 'any', forMinutes: '30', cooldownMinutes: '0', maxAgeMinutes: '', conditions: [newCondition('alerts')] }), metrics)
    expect(value).toEqual({ match: 'any', for_minutes: 30, conditions: [{ source: 'alerts', min_severity: 'moderate' }] })
    expect(toDefinition(draft({ maxAgeMinutes: '2000' }), metrics).errors.max_age_minutes).toBeTruthy()
    expect(toDefinition(draft({ forMinutes: '1.5' }), metrics).errors.for_minutes).toBeTruthy()
  })

  it('needs one to ten conditions', () => {
    expect(toDefinition(draft({ conditions: [] })).errors.conditions).toBeTruthy()
    expect(toDefinition(draft({ conditions: Array.from({ length: 11 }, () => newCondition('alerts')) })).errors.conditions).toBeTruthy()
  })
})

describe('fromDefinition', () => {
  it('round-trips what toDefinition writes', () => {
    const stored: RuleDefinition = {
      match: 'any',
      for_minutes: 15,
      cooldown_minutes: 180,
      max_age_minutes: 90,
      conditions: [
        { source: 'forecast', metric: 'precipitation_probability', operator: 'gte', value: 70, aggregation: 'max', window_hours: 2 },
        { source: 'current', metric: 'temperature', operator: 'between', value: -5, value2: 5, unit: 'fahrenheit', hysteresis: 1 },
        { source: 'daily', metric: 'wind_gust_max', operator: 'gt', value: 20, day_offset: 1 },
        { source: 'current', metric: 'temperature', operator: 'lt' },
        { source: 'forecast', conditions: ['snow'], window_hours: 12 },
        { source: 'alerts', min_severity: 'moderate', alert_types: ['wind'] },
      ],
    }
    const back = toDefinition(fromDefinition(stored), metrics)
    expect(back.errors).toEqual({})
    expect(back.value).toEqual(stored)
  })

  it('reads absent numbers as the zeros the server left out', () => {
    const d = fromDefinition({ match: 'all', conditions: [{ source: 'current', metric: 'temperature', operator: 'lt' }] })
    expect(d.conditions[0]?.value).toBe('0')
    expect(d.cooldownMinutes).toBe('')
  })

  it('fills in the server defaults of a forecast window', () => {
    const d = fromDefinition({ match: 'all', conditions: [{ source: 'forecast', metric: 'temperature', operator: 'gt', value: 30 }] })
    expect(d.conditions[0]?.windowHours).toBe('24')
    expect(d.conditions[0]?.aggregation).toBe('max')
  })
})

describe('words and units', () => {
  it('summarizes a rule in plain words', () => {
    const d = draft({ conditions: [newCondition('forecast', { metric: 'precipitation_probability', value: '70', windowHours: '2' })], cooldownMinutes: '180' })
    expect(summarize(d, { metrics, locations: ['Home'] })).toBe('Trigger at Home when the highest rain probability during the next 2 hours reaches at least 70%. Wait 3 hours after it resolves before triggering again.')
    expect(summarize(draft({ conditions: [newCondition('daily', { metric: 'wind_gust_max', operator: 'gt', value: '20', unit: 'ms' })] }), { metrics, locations: [] })).toBe(
      'Trigger at any saved location when max gusts tomorrow is above 20 m/s.',
    )
  })

  it('joins conditions with and or or', () => {
    const d = draft({ match: 'any', conditions: [newCondition('alerts', { minSeverity: 'severe' }), newCondition('current', { metric: 'temperature', operator: 'lt', value: '-15' })] })
    expect(summarize(d, { metrics })).toBe('Trigger when any of these holds: a severe or extreme official warning is in force or the current temperature is below -15°C.')
  })

  it('lists units and prefers the reader’s', () => {
    expect(unitsFor('speed')).toEqual(['ms', 'kmh', 'mph', 'kn'])
    expect(unitsFor('percent')).toEqual(['percent'])
    expect(preferredUnit('speed', { temperature: 'celsius', wind_speed: 'kmh', precipitation: 'mm', snow: 'cm', pressure: 'hpa', distance: 'km' })).toBe('kmh')
    expect(preferredUnit('percent', undefined)).toBe('percent')
  })

  it('maps server field names to the draft', () => {
    expect(fieldOfServerError('body.definition.conditions[1].value2')).toBe('conditions[1].value2')
    expect(fieldOfServerError('definition.for_minutes')).toBe('for_minutes')
  })

  it('writes minutes', () => {
    expect(minutesWords(45)).toBe('45 minutes')
    expect(minutesWords(180)).toBe('3 hours')
    expect(minutesWords(90)).toBe('1 h 30 min')
    expect(minutesWords(1440)).toBe('1 day')
  })
})
