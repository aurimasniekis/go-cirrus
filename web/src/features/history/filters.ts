import { COMPARISONS, isDate, RANGES, type ComparisonPreset, type RangePreset } from './range'

export const VIEWS = [
  { value: 'observations', label: 'Observations' },
  { value: 'compare', label: 'Period comparison' },
  { value: 'accuracy', label: 'Forecast accuracy' },
] as const
export type View = (typeof VIEWS)[number]['value']

export const CLASSIFICATIONS = [
  { value: 'observed', label: 'Measured' },
  { value: 'modeled_current', label: 'Modeled (current)' },
  { value: 'reanalysis', label: 'Reanalysis' },
] as const
export type ClassificationFilter = (typeof CLASSIFICATIONS)[number]['value']

export const UNITS = [
  { value: 'metric', label: 'Metric' },
  { value: 'imperial', label: 'Imperial' },
  { value: 'canonical', label: 'Canonical (°C, m/s, mm, hPa, m)' },
] as const
export type UnitsFilter = (typeof UNITS)[number]['value']

/** What the History page shows; on the page it is kept in the address. */
export interface HistoryFilters {
  location?: string
  view?: View
  range?: RangePreset
  from?: string
  to?: string
  resolution?: 'hourly' | 'daily'
  provider?: string
  classification?: ClassificationFilter
  /** Comma-separated in the address. */
  metrics?: string[]
  units?: UnitsFilter
  /** Period comparison. */
  compare?: ComparisonPreset
  a1?: string
  a2?: string
  b1?: string
  b2?: string
  /** Metric scored by the accuracy view. */
  score?: string
}

const text = (v: unknown) => (typeof v === 'string' && v ? v : undefined)
const date = (v: unknown) => (isDate(v) ? v : undefined)
const oneOf = <T extends string>(list: readonly { value: T }[], v: unknown): T | undefined => list.find((x) => x.value === v)?.value

/** parseFilters reads filters from the address, dropping what is not valid. */
export function parseFilters(s: Record<string, unknown>): HistoryFilters {
  const metrics = (Array.isArray(s.metrics) ? s.metrics.join(',') : text(s.metrics))
    ?.split(',')
    .map((m) => m.trim())
    .filter((m) => /^[a-z0-9_]+$/.test(m))
  const out: HistoryFilters = {
    location: text(s.location),
    view: oneOf(VIEWS, s.view),
    range: oneOf(RANGES, s.range),
    from: date(s.from),
    to: date(s.to),
    resolution: s.resolution === 'hourly' || s.resolution === 'daily' ? s.resolution : undefined,
    provider: text(s.provider),
    classification: oneOf(CLASSIFICATIONS, s.classification),
    metrics: metrics?.length ? metrics : undefined,
    units: oneOf(UNITS, s.units),
    compare: oneOf(COMPARISONS, s.compare),
    a1: date(s.a1),
    a2: date(s.a2),
    b1: date(s.b1),
    b2: date(s.b2),
    score: text(s.score),
  }
  return Object.fromEntries(Object.entries(out).filter(([, v]) => v !== undefined)) as HistoryFilters
}
