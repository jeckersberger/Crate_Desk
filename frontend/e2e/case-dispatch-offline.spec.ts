import { test, expect } from '@playwright/test'
import { dispatchFixture, articleName } from './case-dispatch.fixture'
test.skip(process.env.CRATEDESK_OFFLINE_SHELL_TEST !== '1', 'Requires production service worker')
test('production offline cold start finds the prepared case and preserves counted quantities', async ({ page, context }) => {
  await dispatchFixture(page, 'counting')
  await page.getByRole('button', { name: 'Inhalt zählen / Prüfung fortsetzen' }).click()
  await page.getByLabel(`Gezählt ${articleName}`).fill('0')
  await expect(page.getByRole('button', { name: 'Inhaltsprüfung verbindlich speichern' })).toBeEnabled()
  await page.evaluate(async () => { await navigator.serviceWorker.ready; if (!navigator.serviceWorker.controller) await new Promise<void>(resolve => navigator.serviceWorker.addEventListener('controllerchange', () => resolve(), { once: true })) })
  await page.unrouteAll(); await (await context.newCDPSession(page)).send('Network.clearBrowserCache'); await context.setOffline(true)
  const cold = await context.newPage(); await cold.goto('/warehouse/flightcases/dispatches')
  await cold.getByRole('button', { name: 'Lokale Ausgabe öffnen' }).click(); await cold.getByRole('button', { name: 'Inhalt zählen / Prüfung fortsetzen' }).click(); await expect(cold.getByLabel(`Gezählt ${articleName}`)).toHaveValue('0')
  await cold.getByLabel(`Gezählt ${articleName}`).fill('3'); await cold.getByRole('button', { name: 'Inhaltsprüfung verbindlich speichern' }).click(); await expect(cold.getByRole('heading', { name: 'Unbestätigter Case-Auftrag' })).toBeVisible()
  await cold.reload(); await expect(cold.getByRole('heading', { name: 'Unbestätigter Case-Auftrag' })).toBeVisible(); await expect(cold.getByRole('region', { name: 'Bestätigter Case-Beleg' })).toHaveCount(0)
})
