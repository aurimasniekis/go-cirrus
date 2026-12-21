import * as React from 'react'

/**
 * Chart colours are tokens of src/styles/tokens.css. Canvas needs real
 * colours, so they are read from the document when a chart is drawn, and the
 * chart is drawn again when the theme changes.
 */
export type ChartColor =
  | 'chart-1'
  | 'chart-2'
  | 'chart-3'
  | 'chart-4'
  | 'chart-5'
  | 'chart-6'
  | 'chart-7'
  | 'chart-8'
  | 'chart-temp'
  | 'chart-temp-soft'
  | 'chart-cold'
  | 'chart-precip'
  | 'chart-precip-soft'
  | 'chart-prob'
  | 'chart-wind'
  | 'chart-band'
  | 'chart-grid'
  | 'chart-axis'
  | 'chart-cursor'
  | 'text-muted'

/** The categorical slots, in their fixed order. */
export const SERIES_COLORS = ['chart-1', 'chart-2', 'chart-3', 'chart-4', 'chart-5', 'chart-6', 'chart-7', 'chart-8'] as const satisfies readonly ChartColor[]

/** Swatch classes of the colours, for legends and tooltips (whole class names, so Tailwind finds them). */
export const SWATCH: Partial<Record<ChartColor, string>> = {
  'chart-1': 'bg-chart-1',
  'chart-2': 'bg-chart-2',
  'chart-3': 'bg-chart-3',
  'chart-4': 'bg-chart-4',
  'chart-5': 'bg-chart-5',
  'chart-6': 'bg-chart-6',
  'chart-7': 'bg-chart-7',
  'chart-8': 'bg-chart-8',
  'chart-temp': 'bg-chart-temp',
  'chart-cold': 'bg-chart-cold',
  'chart-precip': 'bg-chart-precip',
  'chart-prob': 'bg-chart-prob',
  'chart-wind': 'bg-chart-wind',
  'chart-band': 'bg-chart-band',
  'text-muted': 'bg-muted',
}

/** resolveColor reads a token's current value. */
export function resolveColor(token: ChartColor): string {
  if (typeof document === 'undefined') return 'currentColor'
  return getComputedStyle(document.documentElement).getPropertyValue(`--${token}`).trim() || 'currentColor'
}

function subscribe(cb: () => void) {
  if (typeof MutationObserver === 'undefined') return () => {}
  const mo = new MutationObserver(cb)
  mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] })
  return () => mo.disconnect()
}

/** useThemeName is the theme in effect (dark or light), so charts can draw again when it changes. */
export function useThemeName(): string {
  return React.useSyncExternalStore(
    subscribe,
    () => document.documentElement.dataset.theme ?? 'dark',
    () => 'dark',
  )
}
