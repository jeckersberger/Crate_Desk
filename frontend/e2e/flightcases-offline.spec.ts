import { test, expect } from '@playwright/test'
import { fixture } from './flightcases.fixture'
test.skip(process.env.CRATEDESK_OFFLINE_SHELL_TEST !== '1', 'Requires the production shell')
test('downloaded flightcase and unsent counts reopen cold with real browser network disabled', async ({ page, context }) => {
  await fixture(page)
  await page.getByRole('button', { name: 'Öffnen', exact: true }).click()
  await page.getByRole('button', { name: 'Inhalt prüfen / fortsetzen' }).click()
  await page.getByLabel('Gezählt Artikel 001').fill('0')
  await page.evaluate(async () => { await navigator.serviceWorker.ready; if (!navigator.serviceWorker.controller) await new Promise<void>(resolve => navigator.serviceWorker.addEventListener('controllerchange', () => resolve(), { once: true })) })
  await page.unrouteAll(); await (await context.newCDPSession(page)).send('Network.clearBrowserCache'); await context.setOffline(true)
  const cold = await context.newPage(); await cold.goto('/warehouse/flightcases')
  await cold.getByRole('button', { name: 'Lokale Prüfung öffnen' }).click()
  await cold.getByRole('button', { name: 'Inhalt prüfen / fortsetzen' }).click()
  await expect(cold.getByLabel('Gezählt Artikel 001')).toHaveValue('0')
  await cold.getByLabel('Gezählt Artikel 002').fill('7'); await cold.reload()
  await cold.getByRole('button', { name: 'Inhalt prüfen / fortsetzen' }).click()
  await expect(cold.getByLabel('Gezählt Artikel 002')).toHaveValue('7')
  expect(await cold.evaluate(async () => { try { await fetch('/api/v1/flightcases/catalog'); return 'online' } catch { return 'offline' } })).toBe('offline')
})
