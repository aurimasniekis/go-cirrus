/**
 * The rule builder's model. A draft holds what the form shows (text for
 * numbers, so a half-typed value is kept); toDefinition turns it into the
 * RulesDefinition the API stores (internal/rules/definition.go), leaving out
 * what does not apply to a condition's source, and fromDefinition reads one
 * back. The server checks again; these rules mirror its Validate.
 */

import type { MetricInfo, RuleCondition, RuleDefinition, UnitPrefs } from '@/lib/api/types'
import { metricLabel } from '@/features/weather/format'
import { conditionLabel } from '@/features/weather/conditions'

export type Source = RuleCondition['source']
export type Operator = NonNullable<RuleCondition['operator']>
export type Aggregation = NonNullable<RuleCondition['aggregation']>
export type MinSeverity = NonNullable<RuleCondition['min_severity']>

export const SOURCES: { value: Source; label: string; description: string }[] = [
  { value: 'current', label: 'Current conditions', description: 'The latest observation or model estimate' },
  { value: 'forecast', label: 'Hourly forecast', description: 'The forecast over the next hours' },
  { value: 'daily', label: 'Daily forecast', description: 'One day of the daily forecast' },
  { value: 'alerts', label: 'Official warnings', description: 'Warnings in force for the location' },
]

export const OPERATORS: { value: Operator; label: string; symbol: string; words: string }[] = [
  { value: 'gt', label: 'is above', symbol: '>', words: 'is above' },
  { value: 'gte', label: 'is at least', symbol: '≥', words: 'reaches at least' },
  { value: 'lt', label: 'is below', symbol: '<', words: 'is below' },
  { value: 'lte', label: 'is at most', symbol: '≤', words: 'is at most' },
  { value: 'eq', label: 'equals', symbol: '=', words: 'equals' },
  { value: 'neq', label: 'is not', symbol: '≠', words: 'is not' },
  { value: 'between', label: 'is between', symbol: '–', words: 'is between' },
  { value: 'outside', label: 'is outside', symbol: '∉', words: 'is outside' },
]

export const AGGREGATIONS: { value: Aggregation; label: string; words: string }[] = [
  { value: 'max', label: 'Highest', words: 'the highest' },
  { value: 'min', label: 'Lowest', words: 'the lowest' },
  { value: 'sum', label: 'Total', words: 'the total' },
  { value: 'mean', label: 'Average', words: 'the average' },
  { value: 'any', label: 'Any hour', words: 'any hour of' },
]

export const MIN_SEVERITIES: { value: MinSeverity; label: string }[] = [
  { value: 'minor', label: 'Minor or worse' },
  { value: 'moderate', label: 'Moderate or worse' },
  { value: 'severe', label: 'Severe or worse' },
  { value: 'extreme', label: 'Extreme only' },
]

/** MeteoAlarm's awareness types, as Cirrus stores them (lower case). */
export const ALERT_TYPES = ['wind', 'snow-ice', 'thunderstorm', 'fog', 'high-temperature', 'low-temperature', 'coastalevent', 'forest-fire', 'avalanches', 'rain', 'flooding', 'rain-flood'] as const

// ---- Units (internal/weather/units.go) ------------------------------------------------

/** The stored unit of each quantity. */
export const CANONICAL_UNIT: Record<string, string> = {
  temperature: 'celsius',
  speed: 'ms',
  direction: 'degrees',
  precipitation: 'mm',
  snow: 'cm',
  pressure: 'hpa',
  distance: 'm',
  percent: 'percent',
  index: 'index',
  concentration: 'ugm3',
  pollen: 'grains_m3',
  duration: 's',
  irradiance: 'wm2',
  boolean: 'boolean',
}

/** Units a value of a quantity may be given in; quantities not listed have only their canonical unit. */
export const ALLOWED_UNITS: Record<string, string[]> = {
  temperature: ['celsius', 'fahrenheit'],
  speed: ['ms', 'kmh', 'mph', 'kn'],
  precipitation: ['mm', 'in'],
  snow: ['cm', 'in'],
  pressure: ['hpa', 'inhg', 'mmhg'],
  distance: ['m', 'km', 'mi'],
  duration: ['s', 'h'],
}

const SYMBOLS: Record<string, string> = {
  celsius: '°C',
  fahrenheit: '°F',
  ms: 'm/s',
  kmh: 'km/h',
  mph: 'mph',
  kn: 'kn',
  mm: 'mm',
  in: 'in',
  cm: 'cm',
  hpa: 'hPa',
  inhg: 'inHg',
  mmhg: 'mmHg',
  m: 'm',
  km: 'km',
  mi: 'mi',
  percent: '%',
  degrees: '°',
  index: '',
  ugm3: 'µg/m³',
  grains_m3: 'grains/m³',
  s: 's',
  h: 'h',
  wm2: 'W/m²',
  boolean: '',
}

/** unitSymbol writes a unit code as people read it: kmh → "km/h". */
export const unitSymbol = (u: string) => SYMBOLS[u] ?? u

/** unitsFor lists the units a metric's values may be typed in, canonical first. */
export function unitsFor(quantity: string | undefined): string[] {
  if (!quantity) return []
  return ALLOWED_UNITS[quantity] ?? (CANONICAL_UNIT[quantity] ? [CANONICAL_UNIT[quantity]!] : [])
}

/** preferredUnit is the unit the reader set for a quantity in Settings → Units, or the canonical one. */
export function preferredUnit(quantity: string | undefined, prefs: UnitPrefs | undefined): string {
  if (!quantity) return ''
  const byQuantity: Record<string, string | undefined> = {
    temperature: prefs?.temperature,
    speed: prefs?.wind_speed,
    precipitation: prefs?.precipitation,
    snow: prefs?.snow,
    pressure: prefs?.pressure,
    distance: prefs?.distance,
  }
  const u = byQuantity[quantity]
  return u && unitsFor(quantity).includes(u) ? u : (CANONICAL_UNIT[quantity] ?? '')
}

/** canonicalSymbol is the symbol values without a unit are in. */
export const canonicalSymbol = (quantity: string | undefined) => unitSymbol(CANONICAL_UNIT[quantity ?? ''] ?? '')

// ---- Metrics ------------------------------------------------------------------------

/** metricsForSource lists the metrics a condition of a source may test. */
export function metricsForSource(source: Source, metrics: readonly MetricInfo[] | undefined): MetricInfo[] {
  const all = metrics ?? []
  switch (source) {
    case 'current':
      return all.filter((m) => (m.scope === 'point' || m.scope === 'air') && m.quantity !== 'boolean')
    case 'forecast':
      return all.filter((m) => m.scope === 'point' && m.quantity !== 'boolean')
    case 'daily':
      return all.filter((m) => m.scope === 'daily')
    default:
      return []
  }
}

// ---- Draft --------------------------------------------------------------------------

export interface ConditionDraft {
  source: Source
  /** A metric against a threshold, or the weather condition being one of a list. */
  test: 'metric' | 'condition'
  metric: string
  operator: Operator
  value: string
  value2: string
  /** Unit code of value, value2 and hysteresis; empty: canonical. */
  unit: string
  hysteresis: string
  aggregation: Aggregation
  windowHours: string
  dayOffset: string
  conditions: string[]
  minSeverity: MinSeverity
  alertTypes: string[]
}

export interface DefinitionDraft {
  match: 'all' | 'any'
  conditions: ConditionDraft[]
  forMinutes: string
  cooldownMinutes: string
  maxAgeMinutes: string
}

export const MAX_CONDITIONS = 10

export function newCondition(source: Source = 'forecast', o: Partial<ConditionDraft> = {}): ConditionDraft {
  return {
    source,
    test: 'metric',
    metric: source === 'daily' ? 'temperature_max' : source === 'forecast' ? 'precipitation_probability' : 'temperature',
    operator: 'gte',
    value: '',
    value2: '',
    unit: '',
    hysteresis: '',
    aggregation: 'max',
    windowHours: '24',
    dayOffset: '1',
    conditions: [],
    minSeverity: 'moderate',
    alertTypes: [],
    ...o,
  }
}

export function newDefinition(): DefinitionDraft {
  return { match: 'all', conditions: [newCondition('forecast', { value: '70' })], forMinutes: '', cooldownMinutes: '180', maxAgeMinutes: '' }
}

const text = (n: number | undefined | null) => (n === undefined || n === null ? '' : String(n))

/** fromDefinition reads a stored definition into a draft. Absent numbers are 0 to the server: the API leaves zeros out. */
export function fromDefinition(d: RuleDefinition): DefinitionDraft {
  const conditions = (d.conditions ?? []).map((c): ConditionDraft => {
    const base = newCondition(c.source)
    if (c.source === 'alerts') return { ...base, minSeverity: c.min_severity ?? 'minor', alertTypes: c.alert_types ?? [] }
    const codes = c.conditions ?? []
    return {
      ...base,
      test: codes.length ? 'condition' : 'metric',
      metric: c.metric ?? (codes.length ? base.metric : ''),
      operator: c.operator ?? 'gte',
      value: codes.length ? '' : text(c.value ?? 0),
      value2: c.operator === 'between' || c.operator === 'outside' ? text(c.value2 ?? 0) : '',
      unit: c.unit ?? '',
      hysteresis: c.hysteresis ? String(c.hysteresis) : '',
      aggregation: c.aggregation ?? 'max',
      windowHours: c.source === 'forecast' ? text(c.window_hours || 24) : base.windowHours,
      dayOffset: c.source === 'daily' ? text(c.day_offset ?? 0) : base.dayOffset,
      conditions: codes,
    }
  })
  return {
    match: d.match === 'any' ? 'any' : 'all',
    conditions: conditions.length ? conditions : [newCondition()],
    forMinutes: d.for_minutes ? String(d.for_minutes) : '',
    cooldownMinutes: d.cooldown_minutes ? String(d.cooldown_minutes) : '',
    maxAgeMinutes: d.max_age_minutes ? String(d.max_age_minutes) : '',
  }
}

/** Problems by field, named like the server names them: conditions[0].value, for_minutes. */
export type DraftErrors = Record<string, string>

const NUMBER = /^-?(\d+\.?\d*|\.\d+)$/

function num(s: string): number | undefined {
  const t = s.trim().replace(',', '.').replace('−', '-')
  return NUMBER.test(t) ? Number(t) : undefined
}

function whole(s: string, key: string, min: number, max: number, errors: DraftErrors, what: string): number | undefined {
  const t = s.trim()
  if (t === '') return undefined
  const n = num(t)
  if (n === undefined || !Number.isInteger(n) || n < min || n > max) {
    errors[key] = `${what}: a whole number from ${min} to ${max}`
    return undefined
  }
  return n
}

/**
 * toDefinition turns a draft into the definition to store, or says what is
 * wrong with it. `metrics` lets it check that sum adds up accumulations only
 * and that the unit belongs to the metric's quantity.
 */
export function toDefinition(draft: DefinitionDraft, metrics?: readonly MetricInfo[]): { value: RuleDefinition; errors: DraftErrors } {
  const errors: DraftErrors = {}
  if (draft.conditions.length < 1 || draft.conditions.length > MAX_CONDITIONS) errors.conditions = `A rule has 1 to ${MAX_CONDITIONS} conditions`
  const conditions = draft.conditions.map((c, i): RuleCondition => {
    const f = (name: string) => `conditions[${i}].${name}`
    if (c.source === 'alerts') {
      const out: RuleCondition = { source: 'alerts', min_severity: c.minSeverity || 'minor' }
      const types = c.alertTypes.map((t) => t.trim()).filter(Boolean)
      if (types.length) out.alert_types = [...new Set(types)]
      return out
    }
    const out: RuleCondition = { source: c.source }
    if (c.test === 'condition') {
      if (c.source === 'daily') errors[f('conditions')] = 'Daily conditions test metrics'
      if (c.conditions.length === 0) errors[f('conditions')] = 'Choose at least one weather condition'
      out.conditions = [...c.conditions]
      if (c.source === 'forecast') out.window_hours = whole(c.windowHours, f('window_hours'), 1, 240, errors, 'Hours') ?? 24
      return out
    }
    const info = metrics?.find((m) => m.key === c.metric)
    if (!c.metric) errors[f('metric')] = 'Choose what to test'
    else if (metrics && !metricsForSource(c.source, metrics).some((m) => m.key === c.metric)) errors[f('metric')] = `${metricLabel(c.metric)} cannot be tested here`
    out.metric = c.metric
    out.operator = c.operator
    const v = num(c.value)
    if (v === undefined) errors[f('value')] = c.value.trim() ? 'Enter a number' : 'Enter a value'
    if (v !== undefined && v !== 0) out.value = v
    if (c.operator === 'between' || c.operator === 'outside') {
      const v2 = num(c.value2)
      if (v2 === undefined) errors[f('value2')] = c.value2.trim() ? 'Enter a number' : 'Enter the upper bound'
      else if (v !== undefined && v2 < v) errors[f('value2')] = 'At least the lower bound'
      else out.value2 = v2
    }
    const canonical = info ? CANONICAL_UNIT[info.quantity] : undefined
    if (c.unit && c.unit !== canonical) {
      if (info && !unitsFor(info.quantity).includes(c.unit)) errors[f('unit')] = `${unitSymbol(c.unit)} is not a unit of ${metricLabel(c.metric).toLowerCase()}`
      out.unit = c.unit
    }
    if (c.hysteresis.trim()) {
      const h = num(c.hysteresis)
      if (h === undefined || h < 0) errors[f('hysteresis')] = 'A number, 0 or more'
      else if (h > 0) out.hysteresis = h
    }
    if (c.source === 'forecast') {
      out.aggregation = c.aggregation
      if (c.aggregation === 'sum' && info && info.kind !== 'accumulation') errors[f('aggregation')] = 'Total only adds up accumulations, such as precipitation'
      out.window_hours = whole(c.windowHours, f('window_hours'), 1, 240, errors, 'Hours') ?? 24
    }
    if (c.source === 'daily') {
      const d = whole(c.dayOffset, f('day_offset'), 0, 9, errors, 'Day') ?? 0
      if (d) out.day_offset = d
    }
    return out
  })
  const value: RuleDefinition = { match: draft.match, conditions }
  const forMinutes = whole(draft.forMinutes, 'for_minutes', 0, 10080, errors, 'Minutes')
  if (forMinutes) value.for_minutes = forMinutes
  const cooldown = whole(draft.cooldownMinutes, 'cooldown_minutes', 0, 10080, errors, 'Minutes')
  if (cooldown) value.cooldown_minutes = cooldown
  const maxAge = whole(draft.maxAgeMinutes, 'max_age_minutes', 0, 1440, errors, 'Minutes')
  if (maxAge) value.max_age_minutes = maxAge
  return { value, errors }
}

/** fieldOfServerError maps a field the server names (definition.conditions[1].value) to the draft's key (conditions[1].value). */
export const fieldOfServerError = (name: string) => name.replace(/^body\./, '').replace(/^definition\./, '')

// ---- Words --------------------------------------------------------------------------

function amount(v: string, c: ConditionDraft, info: MetricInfo | undefined): string {
  const u = c.unit || (info ? CANONICAL_UNIT[info.quantity] : '') || ''
  const sym = unitSymbol(u)
  const n = v.trim() || '…'
  if (!sym) return n
  return sym === '%' || sym.startsWith('°') ? `${n}${sym}` : `${n} ${sym}`
}

const dayWords = (d: string) => {
  const n = Number(d) || 0
  return n === 0 ? 'today' : n === 1 ? 'tomorrow' : `in ${n} days`
}

/** describeCondition says a condition in plain words: "rain probability reaches at least 70% during the next 2 hours". */
export function describeCondition(c: ConditionDraft, metrics?: readonly MetricInfo[]): string {
  if (c.source === 'alerts') {
    const sev = { minor: 'any official warning', moderate: 'an official warning of moderate severity or worse', severe: 'a severe or extreme official warning', extreme: 'an extreme official warning' }[c.minSeverity]
    return c.alertTypes.length ? `${sev} for ${c.alertTypes.join(' or ')} is in force` : `${sev} is in force`
  }
  const hours = Number(c.windowHours) || 24
  const window = `during the next ${hours === 1 ? 'hour' : `${hours} hours`}`
  if (c.test === 'condition') {
    const names = c.conditions.length ? c.conditions.map((x) => conditionLabel(x).toLowerCase()).join(' or ') : '…'
    return c.source === 'forecast' ? `${names} is forecast ${window}` : `it is ${names} now`
  }
  const info = metrics?.find((m) => m.key === c.metric)
  const what = c.metric ? metricLabel(c.metric).toLowerCase() : 'the value'
  const op = OPERATORS.find((o) => o.value === c.operator)
  const threshold =
    c.operator === 'between' || c.operator === 'outside' ? `${op?.words} ${amount(c.value, c, info)} and ${amount(c.value2, c, info)}` : `${op?.words ?? c.operator} ${amount(c.value, c, info)}`
  switch (c.source) {
    case 'current':
      return `the current ${what} ${threshold}`
    case 'forecast': {
      if (c.aggregation === 'any') return `${what} ${threshold} in any hour ${window}`
      const agg = AGGREGATIONS.find((a) => a.value === c.aggregation)?.words ?? c.aggregation
      return `${agg} ${what} ${window} ${threshold}`
    }
    case 'daily':
      return `${what} ${dayWords(c.dayOffset)} ${threshold}`
  }
  return what
}

/** summarize writes the whole rule as one sentence. */
export function summarize(d: DefinitionDraft, o: { metrics?: readonly MetricInfo[]; locations?: string[] } = {}): string {
  const parts = d.conditions.map((c) => describeCondition(c, o.metrics))
  const joined = parts.length <= 1 ? (parts[0] ?? '…') : `${parts.slice(0, -1).join(', ')} ${d.match === 'any' ? 'or' : 'and'} ${parts.at(-1)}`
  const where = o.locations === undefined ? '' : o.locations.length === 0 ? ' at any saved location' : ` at ${listWords(o.locations)}`
  const lead = parts.length > 1 ? (d.match === 'any' ? 'any of these holds: ' : 'all of these hold: ') : ''
  let s = `Trigger${where} when ${lead}${joined}`
  const forMin = Number(d.forMinutes) || 0
  if (forMin) s += `, for at least ${minutesWords(forMin)}`
  s += '.'
  const cool = Number(d.cooldownMinutes) || 0
  if (cool) s += ` Wait ${minutesWords(cool)} after it resolves before triggering again.`
  return s
}

function listWords(xs: string[]): string {
  return xs.length <= 1 ? (xs[0] ?? '') : `${xs.slice(0, -1).join(', ')} or ${xs.at(-1)}`
}

/** minutesWords: 90 → "1 h 30 min", 180 → "3 hours", 45 → "45 minutes". */
export function minutesWords(m: number): string {
  if (m < 60) return `${m} minute${m === 1 ? '' : 's'}`
  if (m % 1440 === 0) return `${m / 1440} day${m === 1440 ? '' : 's'}`
  if (m % 60 === 0) return `${m / 60} hour${m === 60 ? '' : 's'}`
  return `${Math.floor(m / 60)} h ${m % 60} min`
}
