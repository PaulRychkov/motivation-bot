import { defineConfig, devices } from '@playwright/test'

const port = Number(process.env.UITEST_PORT ?? 18097)
const baseURL = `http://127.0.0.1:${port}`
const camera = ['--use-fake-device-for-media-stream', '--use-fake-ui-for-media-stream']

export default defineConfig({
  testDir: './tests',
  workers: 1,
  fullyParallel: false,
  timeout: 60_000,
  expect: { timeout: 7_000 },
  reporter: [['list']],
  use: {
    baseURL,
    timezoneId: 'Asia/Qyzylorda',
    locale: 'ru-RU',
    permissions: ['camera'],
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
    serviceWorkers: 'block',
    launchOptions: { args: camera, ...(process.env.UITEST_CHROMIUM ? { executablePath: process.env.UITEST_CHROMIUM } : {}) },
  },
  projects: [
    { name: 'unit', testMatch: /model\.spec\.ts/ },
    { name: 'desktop', testIgnore: /model\.spec\.ts/, use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 800 } } },
    {
      name: 'mobile',
      testIgnore: /model\.spec\.ts/,
      use: { browserName: 'chromium', viewport: { width: 393, height: 852 }, deviceScaleFactor: 2, isMobile: true, hasTouch: true },
    },
    {
      name: 'mobile-small',
      testIgnore: /model\.spec\.ts/,
      use: { browserName: 'chromium', viewport: { width: 360, height: 800 }, deviceScaleFactor: 2, isMobile: true, hasTouch: true },
    },
  ],
  webServer: {
    command: `node server.mjs ${port} ../frontend/dist`,
    url: `${baseURL}/healthz`,
    reuseExistingServer: false,
    timeout: 30_000,
  },
})
