import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { mkdirSync } from 'node:fs'
import { chromium, expect, test, type Page } from '@playwright/test'
import { spawnSync } from 'node:child_process'
import { DatabaseSync } from 'node:sqlite'
import { ADMIN, BIN, DATA_ROOT, startServer, type CirrusServer } from '../server'
import { seed } from './seed'

/**
 * The screenshots of the README and the documentation site, taken of the real
 * web interface on invented data (seed.ts): capital cities, made-up weather, no
 * provider ever asked. \`make shots\` regenerates them into site/public/screenshots.
 *
 *   SHOTS_OUT   where the PNG files go (default ../site/public/screenshots)
 *   CIRRUS_BIN  the binary (default ../bin/cirrus, from \`make web build\`)
 */

const here = path.dirname(fileURLToPath(import.meta.url))
const OUT = process.env.SHOTS_OUT ?? path.join(here, '..', '..', '..', 'site', 'public', 'screenshots')
mkdirSync(OUT, { recursive: true })

const DESKTOP = { width: 1440, height: 900 }
const PHONE = { width: 390, height: 844 }

let server: CirrusServer

const DB = path.join(DATA_ROOT, 'shots', 'data', 'cirrus.db')

/**
 * No provider may ever be asked for anything. The database is made first, with the providers a new installation
 * has, and they are switched off before the server starts, so it plans no collection. Once the weather is seeded they
 * are switched on in the database again (see seed.ts), which the running server does not plan from: it reads them
 * for what it shows and never fetches.
 */
function prepare(env: Record<string, string>) {
  const { CIRRUS_BOOTSTRAP_USERNAME: _u, CIRRUS_BOOTSTRAP_PASSWORD: _p, ...plain } = env
  const made = spawnSync(BIN, ['create-admin', '-username', ADMIN.username], { input: ADMIN.password + '\n', env: plain, encoding: 'utf8' })
  if (made.status !== 0) throw new Error('create-admin: ' + made.stderr)
  const db = new DatabaseSync(DB)
  db.exec('UPDATE providers SET enabled = 0')
  db.close()
}

test.beforeAll(async () => {
  server = await startServer('shots', { prepare })
  await seed(server.url, DB)
})
test.afterAll(async () => {
  await server?.stop()
})

async function signedIn(page: Page, viewport: { width: number; height: number }) {
  await page.setViewportSize(viewport)
  await page.goto(server.url + '/sign-in')
  await page.getByLabel('Username').fill(ADMIN.username)
  await page.getByLabel('Password').fill(ADMIN.password)
  await page.getByRole('button', { name: 'Sign in', exact: true }).click()
  await expect(page).not.toHaveURL(/\/sign-in/)
}

/** shot waits for the screen to settle, then saves it by name. */
async function shot(page: Page, name: string, o: { fullPage?: boolean } = {}) {
  await expect(page.locator('[aria-busy="true"], .animate-shimmer')).toHaveCount(0)
  await page.evaluate(() => document.fonts.ready.then(() => undefined))
  await page.waitForTimeout(700)
  await page.mouse.move(0, 0)
  await page.screenshot({ path: path.join(OUT, name + '.png'), fullPage: o.fullPage })
}

/**
 * open starts a browser of its own for a test, so that no test depends on the one before it (the Chromium of some
 * sandboxes cannot open a second page after the first closed).
 */
async function open(viewport: { width: number; height: number }, deviceScaleFactor: number) {
  const args = process.env.SHOTS_BROWSER_ARGS?.split(' ').filter(Boolean) ?? []
  const browser = await chromium.launch({ args })
  const ctx = await browser.newContext({ viewport, deviceScaleFactor, timezoneId: 'Europe/Vilnius', locale: 'en-GB', colorScheme: 'dark', reducedMotion: 'reduce' })
  return { browser, ctx, page: await ctx.newPage() }
}

test('desktop screens', async () => {
  const { browser, page } = await open(DESKTOP, 1)
  await signedIn(page, DESKTOP)

  await page.goto(server.url + '/')
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
  await shot(page, 'home')

  await page.getByRole('radio', { name: 'Side by side' }).click()
  await expect(page.getByRole('list', { name: 'Locations side by side' }).getByRole('listitem')).toHaveCount(4)
  await shot(page, 'home-side-by-side')

  const at = (slug: string, tab?: string) => server.url + '/locations/' + slug + (tab ? '?tab=' + tab : '')
  await page.goto(at('vilnius'))
  await shot(page, 'location')
  await page.goto(at('vilnius', 'forecast'))
  await shot(page, 'forecast')
  await page.goto(at('vilnius', 'sources'))
  await shot(page, 'sources')

  // The nearby roads and rivers sit lower on the overview: scroll to them.
  await page.goto(at('vilnius'))
  await page.getByRole('heading', { name: 'Nearby roads and rivers' }).scrollIntoViewIfNeeded()
  await page.getByRole('heading', { name: 'Nearby roads and rivers' }).evaluate((el) => el.scrollIntoView({ block: 'start' }))
  await page.evaluate(() => window.scrollBy(0, -24))
  await shot(page, 'nearby')

  await page.goto(server.url + '/history?location=vilnius')
  await shot(page, 'history')
  await page.goto(server.url + '/history?location=vilnius&view=accuracy')
  await shot(page, 'accuracy')

  await page.goto(server.url + '/rules?tab=alerts')
  await shot(page, 'alerts')
  await page.goto(server.url + '/rules')
  await shot(page, 'rules')

  await page.goto(server.url + '/integrations?tab=clients')
  await shot(page, 'mcp-clients')

  await page.goto(server.url + '/integrations?tab=requests')
  await shot(page, 'mcp-requests')

  await page.goto(server.url + '/settings/providers')
  await shot(page, 'providers')
  await browser.close()
})

test('phone screens', async () => {
  // A phone: narrow, and twice the pixels.
  const { browser, page: phone } = await open(PHONE, 2)
  await signedIn(phone, PHONE)
  await expect(phone.getByRole('heading', { level: 1 })).toBeVisible()
  await shot(phone, 'phone-home')
  await phone.goto(server.url + '/locations/oslo')
  await expect(phone.getByRole('heading', { level: 1, name: 'Oslo' })).toBeVisible()
  await shot(phone, 'phone-location')
  await browser.close()
})
