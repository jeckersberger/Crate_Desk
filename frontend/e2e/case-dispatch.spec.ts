import { test, expect } from '@playwright/test'
import wire from './case-dispatch-wire.fixture.json' with { type: 'json' }
import { fixture } from './warehouse-bookings.fixture'
import { dispatchFixture, articleName, dispatchId, caseId, projectId } from './case-dispatch.fixture'
test('actual Go manifests, group events and finalized protocols validate through browser readers', async ({ page }) => {
  await fixture(page)
  const result = await page.evaluate(async w => {
    const load = (p: string) => import(p), types = await load('/src/types/caseDispatch.ts'), proof = await load('/src/services/caseDispatchProof.ts'), handover = await load('/src/services/caseDispatchHandover.ts'), protocols = await load('/src/services/handoverProtocols.ts')
    const tenantId = w.inventory.checkout.tenant_id, userId = w.inventory.checkout.actor_id, scope = { tenantId, userId }
    let before = w.inventory.checked.dispatch
    for (const key of ['checkout', 'partial_return', 'items_returned', 'returned'] as const) {
      const wrapper = w.scanner[key], command = w.scanner[`${key}_command`], receipt = wrapper.receipt
      const pending = proof.parsePendingDispatch(scope, { action: command.action, target: before.id, command, before, snapshot: null, policy: null, stocks: receipt.movements.map((m: { before: unknown }) => m.before), resolving: false })
      await proof.verifyDispatchReceipt(scope, pending, receipt)
      handover.parseDispatchEvents(receipt, wrapper.events)
      if (key !== 'returned') { const raw = w.scanner[`${key}_protocol`], p = protocols.parseHandoverProtocol(raw, tenantId, before.project_id, raw.session.id); await protocols.verifyHandoverProtocol(p) }
      before = receipt.dispatch
    }
    await types.parseDispatchReceipt(w.inventory.prepared, tenantId)
    return true
  }, wire)
  expect(result).toBe(true)
})
test('mandatory missing contents block checkout; recommendation requires explicit acknowledgement', async ({ page }) => {
  await dispatchFixture(page, 'blocked')
  await expect(page.getByRole('heading', { name: 'Ausgabe durch Inhaltsprüfung gesperrt' })).toBeVisible()
  await page.getByLabel('Alle angezeigten Positionen gemeinsam ausgeben.').check()
  await expect(page.getByRole('button', { name: 'Case-Ausgabe verbindlich buchen' })).toBeDisabled()
})
test('recommended shortage remains disabled until the exact warning is acknowledged', async ({ page }) => {
  await dispatchFixture(page, 'warning')
  await page.getByLabel('Alle angezeigten Positionen gemeinsam ausgeben.').check()
  await expect(page.getByRole('button', { name: 'Case-Ausgabe verbindlich buchen' })).toBeDisabled()
  await page.getByLabel(/Empfehlung fehlt:/).check()
  await page.getByLabel('Alle angezeigten Positionen gemeinsam ausgeben.').check()
  await expect(page.getByRole('button', { name: 'Case-Ausgabe verbindlich buchen' })).toBeEnabled()
})
for (const mode of ['', 'lost', 'refresh-failed', 'wrong-event']) test(`atomic checkout ${mode || 'confirmed'} retains exact group`, async ({ page }) => {
  const f = await dispatchFixture(page, mode)
  await page.getByLabel('Alle angezeigten Positionen gemeinsam ausgeben.').check()
  await page.getByRole('button', { name: 'Case-Ausgabe verbindlich buchen' }).click()
  if (mode === 'lost' || mode === 'wrong-event') await expect(page.getByRole('heading', { name: 'Unbestätigter Case-Auftrag' })).toBeVisible()
  if (mode === 'lost') { await expect(page.getByRole('button', { name: 'Gespeicherten Auftrag erneut prüfen' })).toBeEnabled(); await page.reload(); await page.getByRole('button', { name: 'Gespeicherten Auftrag erneut prüfen' }).click(); await expect.poll(() => f.writes.length).toBe(2); expect(f.writes[1]).toEqual(f.writes[0]) }
  if (mode === 'wrong-event') { await expect(page.getByRole('region', { name: 'Bestätigter Case-Beleg' })).toHaveCount(0); return }
  await expect(page.getByRole('region', { name: 'Bestätigter Case-Beleg' })).toBeVisible()
  if (mode === 'refresh-failed') { await page.reload(); await expect(page.getByRole('region', { name: 'Bestätigter Case-Beleg' })).toBeVisible(); expect(f.writes).toHaveLength(1) }
})
test('unavailable durable storage prevents case checkout', async ({ page }) => {
  const f = await dispatchFixture(page)
  await page.evaluate(() => {
    const original = Storage.prototype.setItem
    Storage.prototype.setItem = function (key, value) {
      if (key.startsWith('case-dispatch:') && key.endsWith(':pending')) throw new DOMException('Storage blocked', 'QuotaExceededError')
      return original.call(this, key, value)
    }
  })
  await page.getByLabel('Alle angezeigten Positionen gemeinsam ausgeben.').check()
  await page.getByRole('button', { name: 'Case-Ausgabe verbindlich buchen' }).click()
  expect(f.writes).toHaveLength(0)
})
for (const mode of ['cancel', 'wrong-resolve']) test(`fenced recovery ${mode} cannot silently discard uncertain work`, async ({ page }) => {
  const f = await dispatchFixture(page, mode)
  await page.getByLabel('Alle angezeigten Positionen gemeinsam ausgeben.').check(); await page.getByRole('button', { name: 'Case-Ausgabe verbindlich buchen' }).click()
  await expect(page.getByRole('heading', { name: 'Unbestätigter Case-Auftrag' })).toBeVisible()
  await page.getByRole('button', { name: 'Auftragsstatus sicher klären' }).click(); await page.getByRole('button', { name: 'Status jetzt klären' }).click()
  await expect.poll(() => f.resolves.length).toBe(1)
  await expect(page.getByRole('heading', { name: 'Unbestätigter Case-Auftrag' })).toHaveCount(mode === 'cancel' ? 0 : 1)
})
test('offline counted working copy survives cold reload; consecutive scans never count units', async ({ page }) => {
  const f = await dispatchFixture(page, 'counting')
  await page.getByRole('button', { name: 'Inhalt zählen / Prüfung fortsetzen' }).click()
  await page.getByLabel(`Gezählt ${articleName}`).fill('0')
  for (const code of ['CASE-CONTENT-1', 'CASE-CONTENT-2']) { await page.getByLabel('Case-Inhalt scannen').fill(code); await page.getByRole('button', { name: 'Kennung erfassen' }).click(); await expect(page.getByLabel('Case-Inhalt scannen')).toHaveValue('') }
  await expect(page.getByLabel(`Gezählt ${articleName}`)).toHaveValue('0')
  f.failReads(); await page.reload(); await page.getByRole('button', { name: 'Inhalt zählen / Prüfung fortsetzen' }).click()
  await expect(page.getByLabel(`Gezählt ${articleName}`)).toHaveValue('0'); await expect(page.getByText('Erfasste Kennungen (2)')).toBeVisible()
  await page.goto('/warehouse/flightcases/dispatches'); await page.getByRole('button', { name: 'Lokale Ausgabe öffnen' }).click(); await expect(page).toHaveURL(new RegExp(dispatchId))
})
test('two windows preserve a dirty count draft and prevent overwrite', async ({ page, context }) => {
  const f = await dispatchFixture(page, 'counting'), other = await context.newPage()
  await other.route('**/api/v1/**', f.handler); await other.goto(`/warehouse/flightcases/dispatches?dispatch=${dispatchId}`)
  for (const p of [page, other]) await p.getByRole('button', { name: 'Inhalt zählen / Prüfung fortsetzen' }).click()
  await page.getByLabel(`Gezählt ${articleName}`).fill('1'); await expect(page.getByRole('button', { name: 'Inhaltsprüfung verbindlich speichern' })).toBeEnabled()
  await other.getByLabel(`Gezählt ${articleName}`).fill('2'); await expect(other.getByText('Der Entwurf wurde in einem anderen Fenster geändert.', { exact: false })).toBeVisible(); await other.close()
})
test('account change hides prior pending commands and cannot replay them', async ({ page }) => {
  const f = await dispatchFixture(page, 'lost'); await page.getByLabel('Alle angezeigten Positionen gemeinsam ausgeben.').check(); await page.getByRole('button', { name: 'Case-Ausgabe verbindlich buchen' }).click(); await expect(page.getByRole('heading', { name: 'Unbestätigter Case-Auftrag' })).toBeVisible()
  await page.evaluate(async () => { const load = (p: string) => import(p), { useAuthStore } = await load('/src/stores/authStore.ts'); useAuthStore.setState({ sessionId: 'changed', user: { id: 'eeeeeeee-eeee-4eee-8eee-eeeeeeeeeeee', name: 'Anderes Konto', email: 'other@example.invalid' } }) })
  await expect(page.getByRole('heading', { name: 'Unbestätigter Case-Auftrag' })).toHaveCount(0); expect(f.writes).toHaveLength(1)
})
test('desktop and mobile display actual Go fixture as test data', async ({ page }) => {
  await dispatchFixture(page); await expect(page.getByRole('heading', { name: 'Flightcase gemeinsam ausgeben' })).toBeVisible()
  await page.evaluate(() => { const p = document.createElement('p'); p.textContent = 'Testdaten: isolierte Go-Integrationsdaten, keine produktive Buchung'; document.querySelector('main')?.prepend(p) })
  await page.setViewportSize({ width: 1440, height: 1100 }); await page.screenshot({ path: test.info().outputPath('cratedesk-case-dispatch-desktop.png'), fullPage: true }); await page.setViewportSize({ width: 390, height: 844 }); await page.screenshot({ path: test.info().outputPath('cratedesk-case-dispatch-mobile.png'), fullPage: true })
})
test('manager creates explicit project allocation, prepares and records counted contents', async ({ page }) => {
  const f = await dispatchFixture(page)
  await page.goto(`/warehouse/flightcases/dispatches?case=${caseId}&project=${projectId}`)
  await page.getByRole('button', { name: 'Neue Projektzuordnung' }).click()
  await page.getByLabel(`Allokation ${articleName}`).selectOption(wire.inventory.checked.dispatch.lines[0].allocation_id)
  await page.getByLabel(`Quelle ${articleName}`).selectOption('unassigned')
  await page.getByRole('button', { name: 'Ausgabeentwurf verbindlich anlegen' }).click()
  await expect(page.getByRole('heading', { name: 'Ausgabeentwurf angelegt' })).toBeVisible()
  expect(f.writes[0]).toMatchObject({ project_id: projectId, case_id: caseId, lines: [{ equipment_id: wire.inventory.checked.dispatch.lines[0].equipment_id, from_location_id: null, quantity: 3 }] })
  await page.getByRole('button', { name: 'Case verbindlich vorbereiten' }).click(); await page.getByRole('button', { name: 'Case vorbereiten', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Case vorbereitet' })).toBeVisible()
  await page.getByRole('button', { name: 'Inhalt zählen / Prüfung fortsetzen' }).click(); await page.getByLabel(`Gezählt ${articleName}`).fill('3'); await page.getByRole('button', { name: 'Inhaltsprüfung verbindlich speichern' }).click()
  await expect(page.getByRole('heading', { name: 'Inhaltsprüfung erlaubt die Ausgabe' })).toBeVisible()
})
test('partial damaged return retains custody until all units and explicit container return', async ({ page }) => {
  const f = await dispatchFixture(page, 'return')
  await page.getByLabel(`Rückgabemenge ${articleName}`).fill('1'); await page.getByLabel(`Rückgabezustand ${articleName}`).selectOption('damaged'); await page.getByLabel(`Rückgabeziel ${articleName}`).selectOption('unassigned'); await page.getByLabel('Angezeigte Teilmengen und Behälterstatus verbindlich buchen.').check(); await page.getByRole('button', { name: 'Case-Rückgabe verbindlich buchen' }).click()
  await expect(page.getByRole('region', { name: 'Bestätigter Case-Beleg' })).toContainText('2 Stück offen')
  await page.getByLabel(`Rückgabemenge ${articleName}`).fill('2'); await page.getByLabel(`Rückgabeziel ${articleName}`).selectOption('unassigned'); await page.getByLabel('Angezeigte Teilmengen und Behälterstatus verbindlich buchen.').check(); await page.getByRole('button', { name: 'Case-Rückgabe verbindlich buchen' }).click()
  await expect(page.getByRole('region', { name: 'Bestätigter Case-Beleg' })).toContainText('0 Stück offen')
  await page.getByLabel('Der Flightcase-Behälter selbst ist zurück.').check(); await page.getByLabel('Angezeigte Teilmengen und Behälterstatus verbindlich buchen.').check(); await page.getByRole('button', { name: 'Case-Rückgabe verbindlich buchen' }).click()
  await expect(page.getByRole('region', { name: 'Bestätigter Case-Beleg' })).toContainText('Reine Behälterrückgabe')
  expect(f.writes).toHaveLength(3); expect(f.writes[2]).toMatchObject({ returns: [], container_returned: true, expected_stock_revisions: [] })
  await expect(page.getByRole('button', { name: 'Case-Übergabe ohne Unterschrift abschließen' })).toHaveCount(0)
})
test('case handover finalizes the complete confirmed group and retries identical frozen request after lost response', async ({ page }) => {
  const f = await dispatchFixture(page, 'lost-finalize')
  await page.getByLabel('Alle angezeigten Positionen gemeinsam ausgeben.').check(); await page.getByRole('button', { name: 'Case-Ausgabe verbindlich buchen' }).click()
  await page.getByRole('button', { name: 'Case-Übergabe ohne Unterschrift abschließen' }).click(); await expect(page.getByRole('button', { name: 'Gespeicherten Übergabeabschluss erneut prüfen' })).toBeEnabled()
  await page.reload(); await page.getByRole('button', { name: 'Gespeicherten Übergabeabschluss erneut prüfen' }).click(); await expect(page.getByRole('article', { name: 'Übergabeprotokoll' })).toBeVisible()
  expect(f.finalizations).toHaveLength(2); expect(f.finalizations[1]).toEqual(f.finalizations[0]); expect(f.writes).toHaveLength(1)
})
test('valid hashes cannot hide wrong actor, physical deltas, decision or incomplete group', async ({ page }) => {
  await fixture(page)
  const rejected = await page.evaluate(async w => {
    const load = (p: string) => import(p), proof = await load('/src/services/caseDispatchProof.ts'), types = await load('/src/types/caseDispatch.ts'), events = await load('/src/services/caseDispatchHandover.ts')
    const r = w.scanner.checkout.receipt, s = { tenantId: r.tenant_id, userId: r.actor_id }, pending = proof.parsePendingDispatch(s, { action: 'checkout', target: r.dispatch.id, command: w.scanner.checkout_command, before: w.inventory.checked.dispatch, snapshot: null, policy: null, stocks: r.movements.map(m => m.before), resolving: false })
    const results: boolean[] = []
    for (const what of ['actor', 'delta', 'status', 'decision']) {
      const changed = structuredClone(r)
      if (what === 'actor') changed.actor_id = changed.dispatch.case_id
      if (what === 'delta') changed.movements[0].after.quantity_available++
      if (what === 'status') changed.movements[0].after.status = 'retired'
      if (what === 'decision') changed.dispatch.check!.decisions[0].missing_quantity++
      const { sha256: previous, manifest_json: text, ...fields } = changed; void previous; void text
      changed.manifest_json = JSON.stringify(fields); changed.sha256 = [...new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(changed.manifest_json)))].map(n => n.toString(16).padStart(2, '0')).join('')
      try { await proof.verifyDispatchReceipt(s, pending, changed); results.push(false) } catch { results.push(true) }
    }
    try { events.parseDispatchEvents(await types.parseDispatchReceipt(r, s.tenantId), []); results.push(false) } catch { results.push(true) }
    return results
  }, wire)
  expect(rejected).toEqual([true, true, true, true, true])
})
test('stale content proof cannot release a newer dispatch revision', async ({ page }) => {
  const f = await dispatchFixture(page, 'stale'); await page.getByLabel('Alle angezeigten Positionen gemeinsam ausgeben.').check(); await expect(page.getByRole('button', { name: 'Case-Ausgabe verbindlich buchen' })).toBeDisabled(); expect(f.writes).toHaveLength(0)
})
test('lost resolution response reload repeats resolver without resending stock mutation', async ({ page }) => {
  const f = await dispatchFixture(page, 'resolve-lost'); await page.getByLabel('Alle angezeigten Positionen gemeinsam ausgeben.').check(); await page.getByRole('button', { name: 'Case-Ausgabe verbindlich buchen' }).click(); await expect(page.getByRole('heading', { name: 'Unbestätigter Case-Auftrag' })).toBeVisible()
  await page.getByRole('button', { name: 'Auftragsstatus sicher klären' }).click(); await page.getByRole('button', { name: 'Status jetzt klären' }).click(); await expect.poll(() => f.resolves.length).toBe(1); await page.reload(); await page.getByRole('button', { name: 'Gespeicherten Auftrag erneut prüfen' }).click(); await expect(page.getByRole('heading', { name: 'Case-Ausgabe gebucht' })).toBeVisible(); expect(f.resolves).toHaveLength(2); expect(f.resolves[1]).toEqual(f.resolves[0]); expect(f.writes).toHaveLength(1)
})
test('editing accepted counts or observations blocks checkout in the UI and locked command sender', async ({ page }) => {
  const f = await dispatchFixture(page)
  await page.getByLabel('Alle angezeigten Positionen gemeinsam ausgeben.').check(); await expect(page.getByRole('button', { name: 'Case-Ausgabe verbindlich buchen' })).toBeEnabled()
  await page.getByRole('button', { name: 'Inhalt zählen / Prüfung fortsetzen' }).click(); await expect(page.getByLabel(`Gezählt ${articleName}`)).toHaveValue('3'); await page.getByLabel(`Gezählt ${articleName}`).fill('2')
  await expect(page.getByRole('button', { name: 'Case-Ausgabe verbindlich buchen' })).toBeDisabled()
  const rejected = await page.evaluate(async w => { const load = (p: string) => import(p), { caseDispatchCommands } = await load('/src/services/caseDispatchCommands.ts'), { dispatchOwner } = await load('/src/services/caseDispatchStorage.ts'); try { await caseDispatchCommands.send(dispatchOwner(), { action: 'checkout', target: w.inventory.checked.dispatch.id, before: w.inventory.checked.dispatch, snapshot: null, policy: null, stocks: w.scanner.checkout.receipt.movements.map(m => m.before) }, w.scanner.checkout_command); return false } catch { return true } }, wire)
  expect(rejected).toBe(true); expect(f.writes).toHaveLength(0)
  await page.getByLabel(`Gezählt ${articleName}`).fill('3'); await expect(page.getByRole('button', { name: 'Case-Ausgabe verbindlich buchen' })).toBeEnabled()
  await page.getByLabel('Case-Inhalt scannen').fill('SAME-ARTICLE'); await page.getByRole('button', { name: 'Kennung erfassen' }).click(); await expect(page.getByLabel('Case-Inhalt scannen')).toHaveValue(''); await expect(page.getByRole('button', { name: 'Case-Ausgabe verbindlich buchen' })).toBeDisabled()
})
