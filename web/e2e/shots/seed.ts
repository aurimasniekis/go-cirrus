import { DatabaseSync } from 'node:sqlite'
import { admin } from '../api'

/**
 * Invented weather for the documentation screenshots, written straight into a
 * fresh server's database: nothing here comes from a provider, and the server
 * is never allowed to ask one (every provider stays disabled; see shots.spec.ts).
 *
 * Places are capital cities (public coordinates). Weather is a smooth, seeded
 * function of time, so a run looks the same as the one before it, shifted to now.
 */

const H = 3_600_000
const D = 24 * H

/** A small seeded generator, so runs do not differ by chance. */
function rng(seed: number) {
  let a = seed >>> 0
  return () => {
    a = (a + 0x6d2b79f5) >>> 0
    let t = a
    t = Math.imul(t ^ (t >>> 15), t | 1)
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61)
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296
  }
}

export interface City {
  slug: string
  name: string
  country: string
  admin: string
  latitude: number
  longitude: number
  timezone: string
  /** UTC offset in hours in December (no daylight saving then). */
  offset: number
  /** Mean temperature, daily swing, wind and pressure of the invented December. */
  base: number
  swing: number
  /** How far the temperature drifts from day to day, on top of the swing. */
  drift: number
  wind: number
  pressure: number
  wet: number
  phase: number
  sunrise: number
  sunset: number
}

export const CITIES: City[] = [
  { slug: 'vilnius', name: 'Vilnius', country: 'LT', admin: 'Vilnius County', latitude: 54.687, longitude: 25.283, timezone: 'Europe/Vilnius', offset: 2, base: -2.5, swing: 2.2, drift: 3.2, wind: 5, pressure: 1006, wet: 0.5, phase: 0.4, sunrise: 8.7, sunset: 15.8 },
  { slug: 'oslo', name: 'Oslo', country: 'NO', admin: 'Oslo', latitude: 59.913, longitude: 10.752, timezone: 'Europe/Oslo', offset: 1, base: -4.5, swing: 2, drift: 3.2, wind: 3.5, pressure: 1012, wet: 0.35, phase: 1.9, sunrise: 9.1, sunset: 15.3 },
  { slug: 'reykjavik', name: 'Reykjavik', country: 'IS', admin: 'Capital Region', latitude: 64.147, longitude: -21.942, timezone: 'Atlantic/Reykjavik', offset: 0, base: 1.5, swing: 1.2, drift: 3.2, wind: 9, pressure: 998, wet: 0.7, phase: 3.1, sunrise: 11.2, sunset: 15.5 },
  { slug: 'lisbon', name: 'Lisbon', country: 'PT', admin: 'Lisbon', latitude: 38.722, longitude: -9.139, timezone: 'Europe/Lisbon', offset: 0, base: 12.5, swing: 2.8, drift: 1, wind: 4, pressure: 1018, wet: 0.2, phase: 5.2, sunrise: 7.7, sunset: 17.4 },
]

const r1 = (x: number) => Math.round(x * 10) / 10
const clamp = (x: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, x))

/** truth is what the invented sky does at a time: the forecasts and observations are noisy copies of it. */
function truth(c: City, ts: number) {
  const days = ts / D
  const local = (((ts / H + c.offset) % 24) + 24) % 24
  const slow = Math.sin(days * 1.9 + c.phase)
  const mid = Math.sin(days * 4.3 + c.phase * 2)
  const temperature = c.base + c.swing * Math.sin(((local - 9) / 24) * 2 * Math.PI) + c.drift * slow + 0.8 * mid
  const cloud = clamp(55 + 38 * Math.sin(days * 2.6 + c.phase * 1.7) + 12 * mid, 0, 100)
  const wetness = Math.sin(days * 2.6 + c.phase * 1.7 + 0.9) + 2 * c.wet - 1.1
  const precipitation = wetness > 0.55 ? r1((wetness - 0.55) * 1.8 * (0.6 + c.wet)) : 0
  // A gale builds over Vilnius around the time of its yellow wind warning, so the warning and the gust rule agree.
  const gale = c.slug === 'vilnius' ? 7 * Math.exp(-(((ts - (Date.now() + 1 * H)) / (8 * H)) ** 2)) : 0
  const wind = clamp(c.wind * (1 + 0.5 * Math.sin(days * 3.1 + c.phase) + 0.2 * mid) + gale, 0.4, 25)
  const day = local >= c.sunrise && local <= c.sunset ? 1 : 0
  const pressure = c.pressure + 7 * Math.sin(days * 1.5 + c.phase * 0.8)
  const humidity = clamp(78 + 14 * Math.sin(days * 2.6 + c.phase * 1.7 + 0.4) - (day ? 5 : 0), 40, 100)
  const direction = (((220 + 80 * Math.sin(days * 1.3 + c.phase)) % 360) + 360) % 360
  return { temperature, cloud, precipitation, wind, day, pressure, humidity, direction, local }
}

function condition(t: ReturnType<typeof truth>): string {
  const snow = t.temperature <= 0.5
  if (t.precipitation >= 2) return snow ? 'heavy_snow' : 'heavy_rain'
  if (t.precipitation > 0) return snow ? 'snow' : 'rain'
  if (t.cloud > 85) return 'overcast'
  if (t.cloud > 65) return 'cloudy'
  if (t.cloud > 35) return 'partly_cloudy'
  if (t.cloud > 15) return 'mostly_clear'
  return 'clear'
}

const WET_RANK = ['clear', 'mostly_clear', 'partly_cloudy', 'cloudy', 'overcast', 'drizzle', 'rain', 'snow', 'heavy_rain', 'heavy_snow']

interface Sample {
  temperature: number
  apparent_temperature: number
  humidity: number
  pressure_msl: number
  cloud_cover: number
  wind_speed: number
  wind_gust: number
  wind_direction: number
  precipitation: number
  precipitation_probability: number
  is_day: number
  condition: string
}

/** sample is the truth at a time, bent by a provider's bias and a noise that grows with the lead. */
function sample(c: City, ts: number, bias: number, noise: number, rand: () => number): Sample {
  const t = truth(c, ts)
  const n = (k: number) => (rand() - 0.5) * 2 * k * noise
  const temperature = t.temperature + bias + n(1.1)
  const wind = Math.max(0.2, t.wind + n(1.2))
  const precipitation = Math.max(0, t.precipitation + n(0.4) * (t.precipitation > 0 ? 1 : 0.3))
  const out = {
    temperature: r1(temperature),
    apparent_temperature: r1(temperature - 1.2 - wind * 0.45),
    humidity: Math.round(clamp(t.humidity + n(4), 30, 100)),
    pressure_msl: r1(t.pressure + n(1.4)),
    cloud_cover: Math.round(clamp(t.cloud + n(12), 0, 100)),
    wind_speed: r1(wind),
    wind_gust: r1(wind * 1.65 + 0.6),
    wind_direction: Math.round((t.direction + n(22) + 360) % 360),
    precipitation: r1(precipitation < 0.1 ? 0 : precipitation),
    precipitation_probability: Math.round(clamp((precipitation > 0.1 ? 70 : 12) + n(18), 0, 100)),
    is_day: t.day,
    condition: '',
  }
  out.condition = condition({ ...t, temperature: out.temperature, cloud: out.cloud_cover, precipitation: out.precipitation })
  return out
}

const localDate = (c: City, ts: number) => new Date(ts + c.offset * H).toISOString().slice(0, 10)

function worstCondition(list: string[]): string {
  let best = 'clear'
  for (const x of list) if (WET_RANK.indexOf(x) > WET_RANK.indexOf(best)) best = x
  return best
}

interface Rows {
  [metric: string]: number
}

function dailyOf(c: City, points: { ts: number; s: Sample }[]) {
  const byDate = new Map<string, { ts: number; s: Sample }[]>()
  for (const p of points) {
    const d = localDate(c, p.ts)
    byDate.set(d, [...(byDate.get(d) ?? []), p])
  }
  const out: { date: string; coverage: number; hours: number; v: Rows; condition: string }[] = []
  for (const [date, list] of byDate) {
    const col = (m: keyof Sample) => list.map((p) => p.s[m] as number)
    const sum = (a: number[]) => a.reduce((x, y) => x + y, 0)
    const temps = col('temperature')
    out.push({
      date,
      hours: list.length,
      coverage: Math.min(1, list.length / 24),
      condition: worstCondition(list.map((p) => p.s.condition)),
      v: {
        temperature_min: Math.min(...temps),
        temperature_max: Math.max(...temps),
        temperature_mean: r1(sum(temps) / temps.length),
        apparent_temperature_min: Math.min(...col('apparent_temperature')),
        apparent_temperature_max: Math.max(...col('apparent_temperature')),
        precipitation_sum: r1(sum(col('precipitation'))),
        precipitation_hours: col('precipitation').filter((x) => x > 0).length,
        precipitation_probability_max: Math.max(...col('precipitation_probability')),
        wind_speed_max: Math.max(...col('wind_speed')),
        wind_gust_max: Math.max(...col('wind_gust')),
        humidity_mean: Math.round(sum(col('humidity')) / list.length),
        pressure_mean: r1(sum(col('pressure_msl')) / list.length),
      },
    })
  }
  return out.sort((a, b) => a.date.localeCompare(b.date))
}

function insert(db: DatabaseSync, table: string, row: Record<string, unknown>) {
  const keys = Object.keys(row)
  db.prepare('INSERT INTO ' + table + ' (' + keys.join(', ') + ') VALUES (' + keys.map(() => '?').join(', ') + ')').run(...(keys.map((k) => row[k]) as never[]))
}

export interface SeedResult {
  locations: Record<string, string>
}

/** seed arranges everything the screenshots show. dbPath is the server's SQLite file. */
export async function seed(baseURL: string, dbPath: string): Promise<SeedResult> {
  const api = await admin(baseURL)
  const must = async <T>(label: string, p: Promise<{ status: number; body: T }>, ok = [200, 201]) => {
    const r = await p
    if (!ok.includes(r.status)) throw new Error(label + ': ' + r.status + ' ' + JSON.stringify(r.body))
    return r.body
  }

  // Settings of the invented installation. The contact stays empty: it is the operator's own.
  await api.update('/settings/general', (cur: object) => ({ ...cur, timezone: 'Europe/Vilnius', default_location: 'vilnius', service_name: 'Cirrus' }))

  // The providers are switched off while this runs (see shots.spec.ts), so the server asks none of them for anything:
  // the weather below is all there is. MET Norway joins the four a new installation starts with.
  await must('met.no', api.call('POST', '/providers', { type: 'met_norway', slug: 'met-no', name: 'MET Norway', config: {}, accept_terms: true, enabled: false }))

  const locations: Record<string, string> = {}
  for (const [i, c] of CITIES.entries()) {
    const body = await must<{ id: string }>('location ' + c.slug, api.call('POST', '/locations', {
      slug: c.slug, name: c.name, latitude: c.latitude, longitude: c.longitude, timezone: c.timezone, country: c.country, admin: c.admin, privacy: 'exact', position: i,
    }))
    locations[c.slug] = body.id
  }

  const rules: [string, string, object, string, string[]][] = [
    ['Freezing at night', 'The air is below freezing for at least an hour, so roads and paths may ice over.',
      { match: 'all', for_minutes: 60, cooldown_minutes: 180, conditions: [{ source: 'current', metric: 'temperature', operator: 'lt', value: 0, hysteresis: 1 }] }, 'moderate', ['vilnius', 'oslo']],
    ['Strong gusts ahead', 'Gusts above 15 m/s in the next 24 hours.',
      { match: 'all', cooldown_minutes: 360, conditions: [{ source: 'forecast', metric: 'wind_gust', operator: 'gt', value: 15, aggregation: 'max', window_hours: 24 }] }, 'severe', ['vilnius', 'reykjavik']],
    ['Official warning in force', 'A MeteoAlarm warning of moderate severity or worse covers the place.',
      { match: 'all', conditions: [{ source: 'alerts', min_severity: 'moderate' }] }, 'severe', ['vilnius', 'oslo', 'lisbon']],
    ['Wet day tomorrow', 'More than 10 mm of rain or melted snow expected tomorrow.',
      { match: 'all', cooldown_minutes: 720, conditions: [{ source: 'daily', metric: 'precipitation_sum', operator: 'gt', value: 10, day_offset: 1 }] }, 'info', ['reykjavik', 'lisbon']],
  ]
  for (const [name, description, definition, severity, where] of rules) {
    await must('rule ' + name, api.call('POST', '/rules', { name, description, definition, severity, publish: true, enabled: true, locations: where.map((s) => locations[s]) }))
  }

  const clients: [string, string, object][] = [
    ['Desk assistant', 'A chat assistant that answers questions about the weather at home.', { locations: [locations.vilnius, locations.oslo], coordinates: 'approximate', history_days: 90, rate_per_minute: 60 }],
    ['Dashboard agent', 'Reads every place for a wall display.', { all_locations: true, coordinates: 'hidden', history_days: 14, rate_per_minute: 120, tools: ['list_locations', 'get_current_weather', 'get_weather_forecast', 'get_weather_alerts'] }],
    ['Trip planner (paused)', 'An experiment, switched off.', { locations: [locations.lisbon], coordinates: 'approximate', history_days: 30, rate_per_minute: 30, enabled: false }],
  ]
  const clientIds: string[] = []
  for (const [name, description, rest] of clients) {
    const b = await must<{ client?: { id: string }; id?: string }>('client ' + name, api.call('POST', '/mcp-clients', { name, description, ...rest }))
    clientIds.push((b.client?.id ?? b.id)!)
  }

  const providers = await must<{ items: { id: string; slug: string }[] }>('providers', api.call('GET', '/providers'))
  const pid = Object.fromEntries(providers.items.map((p) => [p.slug, p.id])) as Record<string, string>

  const db = new DatabaseSync(dbPath)
  db.exec('PRAGMA busy_timeout = 10000')
  db.exec('BEGIN')
  try {
    fill(db, pid, locations, clientIds)
    db.exec('COMMIT')
  } catch (e) {
    db.exec('ROLLBACK')
    throw e
  } finally {
    db.close()
  }

  // Rules are judged against the seeded weather now, as the server would on a schedule.
  await api.call('POST', '/rules/evaluate')
  return { locations }
}

function fill(db: DatabaseSync, pid: Record<string, string>, loc: Record<string, string>, clientIds: string[]) {
  const now = Math.floor(Date.now() / H) * H
  const first = now - 14 * D

  for (const c of CITIES) {
    const id = loc[c.slug]
    const rand = rng(c.slug.length * 7919 + c.latitude * 100)
    const withObs = c.slug === 'vilnius' ? ['meteo-lt', 'open-meteo'] : ['open-meteo']
    const forecasters = c.slug === 'vilnius' ? ['open-meteo', 'met-no', 'meteo-lt'] : ['open-meteo', 'met-no']
    const bias: Record<string, number> = { 'open-meteo': 0.1, 'met-no': -0.4, 'meteo-lt': 0.3 }
    const noise: Record<string, number> = { 'open-meteo': 0.8, 'met-no': 1.0, 'meteo-lt': 0.7 }

    // Observations, hourly for two weeks: measured by the national service where it has a station, modeled by Open-Meteo.
    for (const p of withObs) {
      const observed = p === 'meteo-lt'
      const points: { ts: number; s: Sample }[] = []
      for (let ts = first; ts <= now; ts += H) {
        const s = sample(c, ts, observed ? -0.2 : 0.1, 0.25, rand)
        points.push({ ts, s })
        insert(db, 'observations', {
          location_id: id, provider_id: pid[p], classification: observed ? 'observed' : 'modeled_current', station: observed ? 'vilniaus-ams' : '',
          observed_at: ts, interval_s: 3600, model: observed ? '' : 'best_match', condition: s.condition,
          temperature: s.temperature, apparent_temperature: s.apparent_temperature, humidity: s.humidity, pressure_msl: s.pressure_msl,
          cloud_cover: s.cloud_cover, wind_speed: s.wind_speed, wind_gust: s.wind_gust, wind_direction: s.wind_direction,
          precipitation: s.precipitation, precipitation_probability: null, is_day: s.is_day, retrieved_at: ts + 10 * 60_000,
        })
      }
      // The latest reading is from the last quarter of an hour, so it is fresh for every provider.
      const latest = Math.floor(Date.now() / 900_000) * 900_000
      if (latest > now) {
        const s = sample(c, latest, observed ? -0.2 : 0.1, 0.25, rand)
        insert(db, 'observations', {
          location_id: id, provider_id: pid[p], classification: observed ? 'observed' : 'modeled_current', station: observed ? 'vilniaus-ams' : '',
          observed_at: latest, interval_s: observed ? 3600 : 900, model: observed ? '' : 'best_match', condition: s.condition,
          temperature: s.temperature, apparent_temperature: s.apparent_temperature, humidity: s.humidity, pressure_msl: s.pressure_msl,
          cloud_cover: s.cloud_cover, wind_speed: s.wind_speed, wind_gust: s.wind_gust, wind_direction: s.wind_direction,
          precipitation: s.precipitation, is_day: s.is_day, retrieved_at: latest + 2 * 60_000,
        })
      }
      for (const d of dailyOf(c, points)) {
        if (d.hours < 1) continue
        insert(db, 'daily_summaries', {
          location_id: id, provider_id: pid[p], date: d.date, classification: observed ? 'observed' : 'modeled_current', condition: d.condition,
          coverage: d.coverage, hours: d.hours, ...d.v, precipitation_probability_max: null, computed_at: now,
        })
      }
    }

    // Forecasts: one snapshot every six hours for a week, each 72 hours long, plus the one made this hour.
    for (const p of forecasters) {
      const issues: number[] = []
      for (let t = Math.floor(now / (6 * H)) * (6 * H) - 7 * D; t <= now; t += 6 * H) issues.push(t)
      for (const [k, issued] of issues.entries()) {
        const at = issued + (p === 'met-no' ? 55 : 25) * 60_000
        const points: { ts: number; s: Sample }[] = []
        for (let ts = issued + H; ts <= issued + 72 * H; ts += H) {
          const lead = (ts - issued) / H
          points.push({ ts, s: sample(c, ts, bias[p], 0.25 + lead / 60 + noise[p] * 0.2, rand) })
        }
        const snap = db.prepare('INSERT INTO forecast_snapshots (location_id, provider_id, model, issued_at, created_at, retrieved_at, last_seen_at, content_hash, first_valid, last_valid, hourly_count, daily_count) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)')
        const daily = dailyOf(c, points).filter((d) => d.hours >= 12)
        const res = snap.run(id, pid[p], p === 'open-meteo' ? 'best_match' : '', issued, at, at, k === issues.length - 1 ? now + 30 * 60_000 : at, p + '-' + c.slug + '-' + issued, points[0].ts, points[points.length - 1].ts, points.length, daily.length)
        const sid = Number(res.lastInsertRowid)
        for (const { ts, s } of points) {
          const { condition: cond, ...vals } = s
          insert(db, 'forecast_hourly', { snapshot_id: sid, valid_at: ts, interval_s: 3600, condition: cond, ...vals })
        }
        for (const d of daily) {
          insert(db, 'forecast_daily', {
            snapshot_id: sid, date: d.date, condition: d.condition, derived: p === 'met-no' ? 1 : 0, coverage: d.coverage,
            sunrise: Date.parse(d.date + 'T00:00:00Z') + (c.sunrise - c.offset) * H, sunset: Date.parse(d.date + 'T00:00:00Z') + (c.sunset - c.offset) * H,
            ...d.v,
          })
        }
      }
    }

    // Air quality for two of the places, an hour at a time around now.
    if (c.slug === 'vilnius' || c.slug === 'lisbon') {
      for (let ts = now - 24 * H; ts <= now + 48 * H; ts += H) {
        const t = truth(c, ts)
        const pm = Math.max(2, 9 + 8 * Math.sin(ts / D * 2.2 + c.phase) + (c.slug === 'vilnius' ? 6 : 0))
        insert(db, 'air_quality', {
          location_id: id, provider_id: pid['open-meteo'], valid_at: ts, classification: ts <= now ? 'modeled_current' : 'forecast',
          european_aqi: Math.round(pm * 2.1), us_aqi: Math.round(pm * 3.1), pm2_5: r1(pm), pm10: r1(pm * 1.5), nitrogen_dioxide: r1(14 + t.wind * -0.8 + 9),
          ozone: r1(48 + 10 * Math.sin(ts / D * 6.28)), sulphur_dioxide: r1(2.1), carbon_monoxide: Math.round(190 + pm * 3), retrieved_at: now,
        })
      }
    }
  }

  // Which station and regions answer for Vilnius, and for the others which warning regions.
  const bind = (slug: string, p: string, kind: string, code: string, name: string, extra: Record<string, unknown> = {}) =>
    insert(db, 'location_bindings', { location_id: loc[slug], provider_id: pid[p], kind, code, name, auto: 1, updated_at: now, ...extra })
  bind('vilnius', 'meteo-lt', 'station', 'vilniaus-ams', 'Vilnius', { latitude: 54.6258, longitude: 25.1067, distance_m: 9800 })
  bind('vilnius', 'meteo-lt', 'place', 'vilnius', 'Vilnius', { latitude: 54.687, longitude: 25.283, distance_m: 0 })
  bind('vilnius', 'meteoalarm', 'region', 'LT001', 'Vilnius County')
  bind('oslo', 'meteoalarm', 'region', 'NO001', 'Oslo')
  bind('lisbon', 'meteoalarm', 'region', 'PT011', 'Lisbon')

  // Warnings: one in force in Vilnius, one coming for Oslo, one that has ended.
  const alert = (n: number, o: { loc: string[]; country: string; status: string; event: string; level: string; severity: string; type: string; head: string; text: string; instruction: string; onset: number; expires: number; area: string }) => {
    const id = 'alr_demo' + n
    insert(db, 'weather_alerts', {
      id, provider_id: pid['meteoalarm'], provider_alert_id: 'demo-' + n, thread_id: 'demo-thread-' + n, country: o.country, status: o.status, msg_type: 'Alert',
      sender: o.country === 'NO' ? 'MET Norway' : 'LHMT', authority: o.country === 'NO' ? 'Norwegian Meteorological Institute' : 'Lithuanian Hydrometeorological Service', event: o.event, headline: o.head, description: o.text,
      instruction: o.instruction, severity: o.severity, certainty: 'Likely', urgency: o.status === 'upcoming' ? 'Future' : 'Immediate', level: o.level, type: o.type, language: 'en',
      web: 'https://meteoalarm.org', sent_at: o.onset - 3 * H, effective_at: o.onset - 3 * H, onset_at: o.onset, expires_at: o.expires,
      areas: JSON.stringify([{ description: o.area }]), translations: JSON.stringify([{ language: 'en', event: o.event, headline: o.head, description: o.text, instruction: o.instruction }]),
      references_ids: '[]', raw: '{}', first_seen_at: o.onset - 3 * H, last_seen_at: now, updated_at: now,
    })
    for (const l of o.loc) insert(db, 'weather_alert_locations', { alert_id: id, location_id: loc[l], match: 'region' })
    insert(db, 'weather_alert_history', { alert_id: id, at: o.onset - 3 * H, from_status: '', to_status: 'upcoming', note: 'first seen' })
    if (o.status !== 'upcoming') insert(db, 'weather_alert_history', { alert_id: id, at: o.onset, from_status: 'upcoming', to_status: o.status, note: '' })
  }
  alert(1, { loc: ['vilnius'], country: 'LT', status: 'active', event: 'Wind', level: 'yellow', severity: 'moderate', type: 'wind', head: 'Yellow wind warning for Vilnius County',
    text: 'Gusts of 15 to 20 m/s are expected, strongest in the next few hours. Branches may fall and travel may be disrupted.', instruction: 'Secure loose objects outdoors and take care when driving.',
    onset: now - 2 * H, expires: now + 10 * H, area: 'Vilnius County' })
  alert(2, { loc: ['oslo'], country: 'NO', status: 'ended', event: 'Snow and ice', level: 'yellow', severity: 'moderate', type: 'snow-ice', head: 'Yellow snow and ice warning for Oslo',
    text: 'Snow showers will give slippery roads from tomorrow morning. Expect 3 to 6 cm of new snow.', instruction: 'Allow extra time for journeys.',
    onset: now - 60 * H, expires: now - 36 * H, area: 'Oslo' })
  alert(3, { loc: ['lisbon'], country: 'PT', status: 'expired', event: 'Rain', level: 'yellow', severity: 'minor', type: 'rain', head: 'Yellow rain warning for Lisbon',
    text: 'Showers, at times heavy, with up to 20 mm in six hours.', instruction: '', onset: now - 40 * H, expires: now - 20 * H, area: 'Lisbon' })

  // Road stations and river gauges around Vilnius, with a day of readings each.
  const sensor = (p: string, code: string, kind: string, name: string, detail: string, lat: number, lon: number) =>
    insert(db, 'sensors', { provider_id: pid[p], code, kind, name, detail, latitude: lat, longitude: lon, updated_at: now })
  const reading = (p: string, code: string, ts: number, vals: Record<string, number>, states: Record<string, { code: string; text: string }> = {}) =>
    insert(db, 'sensor_readings', { provider_id: pid[p], code, measured_at: ts, vals: JSON.stringify(vals), details: JSON.stringify({ states }), retrieved_at: ts + 60_000 })
  const roads: [string, string, string, number, number, number, string][] = [
    ['road-north', 'Northern bypass', 'A1, km 12', 54.735, 25.252, -1.6, 'wet'],
    ['road-east', 'Eastern ring', 'A14, km 4', 54.683, 25.346, -2.4, 'damp'],
    ['road-south', 'Southern bridge', 'A4, km 9', 54.629, 25.268, 0.8, 'wet'],
    ['road-west', 'Western junction', 'A16, km 7', 54.69, 25.184, -3.1, 'frost'],
  ]
  for (const [code, name, detail, lat, lon, tmp, surface] of roads) {
    sensor('via-lietuva', code, 'road', name, detail, lat, lon)
    // Hourly for a day, and the latest a few minutes ago.
    const stamps = [...Array.from({ length: 26 }, (_, k) => now - (26 - k) * H + k * 60_000), Date.now() - (4 + roads.findIndex((r) => r[0] === code) * 3) * 60_000]
    for (const ts of stamps) {
      const t = truth(CITIES[0], ts)
      const k = roads.findIndex((r) => r[0] === code)
      reading('via-lietuva', code, ts, { road_surface_temperature: r1(tmp + (t.temperature - truth(CITIES[0], Date.now()).temperature)), temperature: r1(t.temperature - 0.2 * k), road_friction: surface === 'frost' ? 0.42 : r1(0.62 + 0.04 * k), visibility: 9000 - 600 * k, wind_speed: r1(t.wind + 0.4 * k), wind_direction: Math.round(t.direction + 12 * k) },
        { road_surface: { code: surface, text: surface } })
    }
  }
  const rivers: [string, string, string, number, number, number][] = [
    ['gauge-neris', 'Neris, city centre', 'Neris', 54.6908, 25.2632, 214],
    ['gauge-vilnia', 'Vilnia, upstream', 'Vilnia', 54.6786, 25.3089, 96],
  ]
  for (const [code, name, detail, lat, lon, level] of rivers) {
    sensor('meteo-lt', code, 'river', name, detail, lat, lon)
    const slope = level > 150 ? 0.6 : -0.25
    for (const ts of [...Array.from({ length: 26 }, (_, k) => now - (26 - k) * H + k * 60_000), Date.now() - 9 * 60_000]) {
      reading('meteo-lt', code, ts, { water_level: Math.round(level + (ts - (now - 26 * H)) / H * slope + 2 * Math.sin(ts / D * 5)), water_temperature: 0.4 })
    }
  }

  // The request log of the MCP clients.
  const tools = ['get_current_weather', 'get_weather_forecast', 'get_weather_alerts', 'list_locations', 'get_weather_history']
  const rr = rng(42)
  for (const [i, cid] of clientIds.entries()) {
    if (i === 2) continue
    const n = i === 0 ? 38 : 120
    for (let k = 0; k < n; k++) {
      insert(db, 'mcp_requests', { at: now - Math.floor(rr() * 2 * D), client_id: cid, tool: tools[Math.floor(rr() * tools.length)], outcome: rr() < 0.96 ? 'ok' : 'denied', status: 200, duration_ms: 20 + Math.floor(rr() * 140), request_id: 'req-' + i + '-' + k })
    }
    db.prepare('UPDATE mcp_clients SET request_count = ?, last_used_at = ? WHERE id = ?').run(n, now - 25 * 60_000, cid)
  }

  // The providers are switched on only now, in the database: the running server plans collection when its settings change
  // through its API, never for this, and every screen reads them as a running installation's, healthy a while ago.
  db.prepare("UPDATE providers SET enabled = 1, health = 'ok', last_success_at = ?, consecutive_failures = 0").run(Date.now() - 12 * 60_000)
}
