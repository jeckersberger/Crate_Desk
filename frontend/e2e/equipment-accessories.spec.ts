import { expect, test, type Page } from '@playwright/test'
import { accessory, cable, equipment, photoFixture, project, stand } from './equipment-photos.fixture'
import { pick } from './picker.fixture'

const panel = (page: Page) => page.getByRole('region', { name: 'Zubehör', exact: true })

test('Zubehör eintragen, ändern und entfernen', async ({ page }) => {
  const f = await photoFixture(page)
  await page.goto(`/equipment/${equipment}`)
  await expect(panel(page)).toContainText('Noch kein Zubehör eingetragen.')
  await panel(page).getByRole('button', { name: 'Zubehör hinzufügen' }).click()
  await pick(panel(page), 'Artikel', 'Netzkabel 5 m')
  await panel(page).getByLabel('Menge je Stück').fill('2')
  await panel(page).getByRole('button', { name: 'Speichern' }).click()
  await expect(panel(page).getByRole('listitem')).toContainText('2 Stück · Gehört immer dazu')
  expect(f.writes.at(-1)).toMatchObject({ method: 'PUT', path: `/api/v1/equipment/${equipment}/accessories/${cable}`, body: { quantity: 2, required: true } })
  await panel(page).getByRole('button', { name: 'Netzkabel 5 m ändern' }).click()
  await panel(page).getByLabel('Zuordnung').selectOption('suggested')
  await panel(page).getByRole('button', { name: 'Speichern' }).click()
  await expect(panel(page).getByRole('listitem')).toContainText('2 Stück · Vorschlag')
  await panel(page).getByRole('button', { name: 'Netzkabel 5 m entfernen' }).click()
  await expect(panel(page)).toContainText('Noch kein Zubehör eingetragen.')
})

test('ein Kreis wird verständlich abgelehnt', async ({ page }) => {
  await photoFixture(page)
  await page.goto(`/equipment/${equipment}`)
  await panel(page).getByRole('button', { name: 'Zubehör hinzufügen' }).click()
  await pick(panel(page), 'Artikel', 'Stativ')
  await panel(page).getByRole('button', { name: 'Speichern' }).click()
  await expect(panel(page).getByRole('alert')).toContainText('hat dieses Gerät selbst als Zubehör')
  await expect(panel(page).getByRole('form', { name: 'Zubehör eintragen' })).toBeVisible()
})

async function assign(page: Page) {
  await page.goto(`/projects/${project}`)
  await page.locator('.tabBar button').filter({ hasText: 'Equipment' }).click()
  await page.getByRole('button', { name: 'Equipment zuweisen' }).click()
  await pick(page, 'Gerät', 'LED Scheinwerfer')
  return page.getByRole('group', { name: 'Zubehör gleich mit zuweisen' })
}
const accessories = [accessory(cable, 'Netzkabel 5 m', { quantity: 2 }), accessory(stand, 'Stativ', { required: false })]

test('beim Zuweisen ist „immer dazu“ vorausgewählt und richtet sich nach der Menge', async ({ page }) => {
  const f = await photoFixture(page, { accessories })
  const offer = await assign(page)
  await expect(offer.getByRole('checkbox', { name: /Netzkabel/ })).toBeChecked()
  await expect(offer.getByRole('checkbox', { name: /Stativ/ })).not.toBeChecked()
  await page.getByLabel('Menge', { exact: true }).fill('3')
  await expect(offer.getByLabel('Menge Netzkabel 5 m')).toHaveValue('6')
  await page.getByRole('button', { name: 'Zuweisen', exact: true }).click()
  await expect(page.getByRole('status').filter({ hasText: '3 × LED Scheinwerfer zugewiesen.' })).toBeVisible()
  expect(f.writes.map(write => [write.body?.equipment_id, write.body?.quantity])).toEqual([[equipment, 3], [cable, 6]])
  expect(new Set(f.writes.map(write => write.key)).size).toBe(2)
})

test('abgewähltes Zubehör bleibt weg, ein Vorschlag lässt sich dazunehmen', async ({ page }) => {
  const f = await photoFixture(page, { accessories })
  const offer = await assign(page)
  await offer.getByRole('checkbox', { name: /Netzkabel/ }).uncheck()
  await offer.getByRole('checkbox', { name: /Stativ/ }).check()
  await page.getByRole('button', { name: 'Zuweisen', exact: true }).click()
  await expect.poll(() => f.writes.map(write => write.body?.equipment_id)).toEqual([equipment, stand])
})

test('nicht verfügbares Zubehör wird genannt, das Übrige trotzdem zugewiesen', async ({ page }) => {
  const f = await photoFixture(page, { accessories: [accessories[0], accessory(stand, 'Stativ')], allocate: id => id === cable ? { status: 409, message: 'Nicht genügend Bestand im Projektzeitraum.' } : undefined })
  await assign(page)
  await page.getByRole('button', { name: 'Zuweisen', exact: true }).click()
  await expect(page.locator('.accessory-problems')).toContainText('Netzkabel 5 m wurde nicht zugewiesen: Nicht genügend Bestand im Projektzeitraum.')
  expect(f.writes.map(write => write.body?.equipment_id)).toEqual([equipment, cable, stand])
})

test('ohne Zubehör bleibt das Zuweisen wie bisher', async ({ page }) => {
  await photoFixture(page)
  const offer = await assign(page)
  await expect(page.getByRole('button', { name: 'Zuweisen', exact: true })).toBeEnabled()
  await expect(offer).toHaveCount(0)
})
