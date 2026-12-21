import { admin } from './api'
import { expect, expectGoodPage, signIn, test } from './fixtures'

// Home sets several locations side by side. Providers are turned off first,
// so the server makes no requests to them: the columns show what a location
// without data yet shows.
test('home shows locations side by side', async ({ page, baseURL }) => {
  const api = await admin(baseURL!)
  const providers = await api.call<{ items: { id: string; type: string; config: unknown }[] }>('GET', '/providers')
  for (const p of providers.body.items) await api.update(`/providers/${p.id}`, (cur: { type: string; config: unknown }) => ({ type: cur.type, config: cur.config, enabled: false }))
  for (const [name, latitude, longitude] of [
    ['Harbour', 54.71, 21.12],
    ['Hill', 54.9, 23.9],
  ] as const) {
    const r = await api.call('POST', '/locations', { name, latitude, longitude, timezone: 'Europe/Vilnius' })
    expect(r.status, JSON.stringify(r.body)).toBe(201)
  }

  await signIn(page)
  await page.getByRole('radio', { name: 'Side by side' }).click()
  await expect(page.getByRole('heading', { name: 'Next 48 hours, side by side' })).toBeVisible()
  const columns = page.getByRole('list', { name: 'Locations side by side' }).getByRole('listitem')
  await expect(columns).toHaveCount(2)
  await expectGoodPage(page)

  // Hiding one leaves the other; the last one shown cannot be hidden.
  const picker = page.getByRole('group', { name: 'Locations shown side by side' })
  await picker.getByRole('button', { name: 'Hill' }).click()
  await expect(columns).toHaveCount(1)
  await expect(picker.getByRole('button', { name: 'Harbour' })).toBeDisabled()

  // The layout is remembered by this browser.
  await page.reload()
  await expect(columns).toHaveCount(1)
  await page.getByRole('radio', { name: 'One location' }).click()
  await expect(page.getByRole('heading', { name: 'Next 48 hours', exact: true })).toBeVisible()
})
