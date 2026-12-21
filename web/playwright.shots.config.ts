import { defineConfig } from '@playwright/test'

// The documentation screenshots (e2e/shots): `make shots`. Not part of `make e2e`.
export default defineConfig({
  testDir: './e2e/shots',
  outputDir: 'test-results/shots',
  fullyParallel: false,
  workers: 1,
  reporter: 'list',
  timeout: 180_000,
  use: { timezoneId: 'Europe/Vilnius', locale: 'en-GB', colorScheme: 'dark', reducedMotion: 'reduce' },
})
