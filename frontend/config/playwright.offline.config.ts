import { defineConfig } from '@playwright/test'
import { fileURLToPath } from 'node:url'
import { resolve } from 'node:path'

const frontend = fileURLToPath(new URL('../', import.meta.url))
process.env.CRATEDESK_OFFLINE_SHELL_TEST = '1'
export default defineConfig({
  testDir: resolve(frontend, 'e2e'),
  testMatch: ['offline-shell.spec.ts', 'flightcases-offline.spec.ts', 'warehouse-bookings-offline.spec.ts', 'case-dispatch-offline.spec.ts'],
  outputDir: process.env.PLAYWRIGHT_OFFLINE_OUTPUT_DIR || resolve(frontend, 'test-results/offline-shell'),
  timeout: 60000,
  workers: 1,
  retries: 0,
  use: { baseURL: 'http://127.0.0.1:5185', headless: true, serviceWorkers: 'allow' },
  webServer: {
    command: 'npm run preview -- --host 127.0.0.1 --port 5185 --strictPort',
    cwd: frontend,
    url: 'http://127.0.0.1:5185',
    reuseExistingServer: false,
    timeout: 30000,
  },
})
