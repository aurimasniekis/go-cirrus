// Bundles the Weather Icons (Iconify set "wi", Erik Flowers, OFL-1.1) that
// src/features/weather/icons.tsx names into src/features/weather/wi-icons.gen.json,
// so the app carries those few icons and never asks the Iconify API.
// Run `pnpm run gen:weather-icons` after changing the names; the JSON is committed.
import { readFileSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { getIcons } from '@iconify/utils'

const root = path.join(path.dirname(fileURLToPath(import.meta.url)), '..')
const source = readFileSync(path.join(root, 'src/features/weather/icons.tsx'), 'utf8')
const names = [...new Set([...source.matchAll(/'wi:([a-z0-9-]+)'/g)].map((m) => m[1]))].sort()
const set = JSON.parse(readFileSync(path.join(root, 'node_modules/@iconify-json/wi/icons.json'), 'utf8'))
const subset = getIcons(set, names, true)
if (!subset) throw new Error('no icons found')
const missing = names.filter((n) => !subset.icons[n] && !subset.aliases?.[n])
if (missing.length) throw new Error(`not in @iconify-json/wi: ${missing.join(', ')}`)
writeFileSync(path.join(root, 'src/features/weather/wi-icons.gen.json'), JSON.stringify(subset, null, 1) + '\n')
console.log(`${names.length} icons`)
