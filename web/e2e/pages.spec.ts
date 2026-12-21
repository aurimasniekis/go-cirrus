import { expect, expectGoodPage, isPhone, signIn, test } from './fixtures'

// Every screen opens, without console errors, accessible and without
// sideways scrolling, on an empty server.
const pages: { path: string; heading: string | RegExp }[] = [
  { path: '/', heading: 'Home' },
  { path: '/locations', heading: 'Locations' },
  { path: '/history', heading: 'History' },
  { path: '/rules', heading: 'Rules & Alerts' },
  { path: '/rules/new', heading: 'New rule' },
  { path: '/integrations', heading: 'MCP & Events' },
  { path: '/settings/general', heading: 'General' },
  { path: '/settings/providers', heading: 'Weather Providers' },
  { path: '/settings/units', heading: 'Units' },
  { path: '/settings/collection', heading: 'Collection' },
  { path: '/settings/retention', heading: 'Storage & Retention' },
  { path: '/settings/network', heading: 'Network' },
  { path: '/settings/health', heading: 'System Health' },
]

test('sign-in page', async ({ page }) => {
  await page.goto('/')
  await expect(page).toHaveURL(/\/sign-in/)
  await expectGoodPage(page)
})

for (const p of pages) {
  test(`${p.path} opens`, async ({ page }) => {
    await signIn(page)
    await page.goto(p.path)
    await expect(page.getByRole('heading', { level: 1, name: p.heading })).toBeVisible()
    await expectGoodPage(page)
  })
}

test('navigation reaches every main screen', async ({ page }) => {
  test.skip(isPhone(page), 'the phone tab bar is covered by the pages test')
  await signIn(page)
  for (const [link, heading] of [
    ['Locations', 'Locations'],
    ['History', 'History'],
    ['Rules & Alerts', 'Rules & Alerts'],
    ['MCP & Events', 'MCP & Events'],
    ['Home', 'Home'],
  ] as const) {
    await page.getByRole('navigation').getByRole('link', { name: link, exact: true }).first().click()
    await expect(page.getByRole('heading', { level: 1, name: heading })).toBeVisible()
  }
})
