import { defineConfig } from '@playwright/test'
import { resolve } from 'node:path'
import { fileURLToPath } from 'node:url'

// Abläufe gegen eine laufende Testinstallation mit echten Diensten und echter Datenbank.
// Sie legen Kontakte, Projekte und Rechnungen an: nie gegen das Produktivsystem starten.
const required = (name: string) => {
  const value = process.env[name]
  if (!value) throw new Error(`Bitte ${name} setzen (Adresse und Zugang einer Testinstallation).`)
  return value
}
const baseURL = required('E2E_BASE_URL')
for (const name of ['TEST_TENANT', 'TEST_EMAIL', 'TEST_PASSWORD']) required(name)
if (!['localhost', '127.0.0.1'].includes(new URL(baseURL).hostname)) throw new Error('E2E_BASE_URL muss auf diesen Rechner zeigen.')

const frontend = fileURLToPath(new URL('../', import.meta.url))
export default defineConfig({
  testDir: resolve(frontend, 'e2e/live'),
  testMatch: '*.live.ts',
  outputDir: process.env.PLAYWRIGHT_LIVE_OUTPUT_DIR || resolve(frontend, 'test-results/live'),
  timeout: 45_000,
  retries: 0,
  use: { baseURL, headless: true, screenshot: 'only-on-failure' },
})
