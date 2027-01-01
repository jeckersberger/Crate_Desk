import { defineConfig } from '@playwright/test'
import { networkBrowser, networkHost } from './e2e/http-address.fixture'

// E2E_PORT erlaubt mehrere getrennte Testlaeufe nebeneinander.
const port = Number(process.env.E2E_PORT || 5173)
// E2E_HTTP=1 laesst alle Tests wie im eigenen Netz ohne HTTPS laufen.
const http = process.env.E2E_HTTP === '1'

export default defineConfig({
  testDir: './e2e',
  timeout: 30_000,
  retries: 0,
  use: {
    baseURL: `http://${http ? networkHost : 'localhost'}:${port}`,
    launchOptions: http ? networkBrowser : {},
    headless: true,
    screenshot: 'only-on-failure',
    trace: process.env.CI ? 'retain-on-failure' : 'off',
  },
  webServer: {
    command: `npm run dev -- --port ${port} --strictPort`,
    env: { VITE_CACHE_DIR: `node_modules/.vite-e2e-${port}` },
    url: `http://localhost:${port}`,
    reuseExistingServer: true,
    timeout: 60_000,
  },
})
