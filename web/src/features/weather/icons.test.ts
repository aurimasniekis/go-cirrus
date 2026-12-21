import { readFileSync } from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'
import { CONDITIONS } from './conditions'
import { conditionIconName, METRIC_ICONS } from './icons'
import WI from './wi-icons.gen.json'

const bundled = (name: string) => name.startsWith('wi:') && name.slice(3) in WI.icons

describe('weather icons', () => {
  it('draws every condition, by day and night, from the bundled set', () => {
    for (const c of CONDITIONS) {
      expect(bundled(conditionIconName(c, true)), c).toBe(true)
      expect(bundled(conditionIconName(c, false)), c).toBe(true)
    }
    expect(conditionIconName('clear', false)).toBe('wi:night-clear')
    expect(conditionIconName('rain', false)).toBe('wi:rain')
    expect(conditionIconName(undefined)).toBe('wi:na')
    expect(conditionIconName('volcanic_ash')).toBe('wi:na')
  })

  it('bundles every metric icon', () => {
    for (const n of Object.values(METRIC_ICONS)) expect(bundled(n), n).toBe(true)
  })

  it('bundles exactly the icons icons.tsx names (pnpm run gen:weather-icons)', () => {
    const source = readFileSync(path.join(__dirname, 'icons.tsx'), 'utf8')
    const named = [...new Set([...source.matchAll(/'wi:([a-z0-9-]+)'/g)].map((m) => m[1]))].sort()
    expect(Object.keys(WI.icons).sort()).toEqual(named)
  })
})
