import { crc32, deflateRawSync } from 'node:zlib'
import { expect, test, type Page } from '@playwright/test'
import { serve, type Row } from './core.fixture'
import { addMonths, dayOrder, parseMeasurement, parseMoment, parseResult } from '../src/pages/Maintenance/echeckImport/values'
import { guessMapping, suggest } from '../src/pages/Maintenance/echeckImport/columns'

const id = (n: number) => `87fb1cc5-22c6-4361-adde-5ed6cf8b7f${n}`
const DEVICES = [
  { id: id(10), name: 'Schuko-Verlängerung 10 m', barcode: 'KAB-1', serial_number: 'SN-1', sku: 'KAB' },
  { id: id(11), name: 'Kabeltrommel 50 m', barcode: 'KAB-2', serial_number: 'SN-2', sku: 'TROMMEL' },
  { id: id(12), name: 'Aktivbox links', barcode: 'BOX-1', serial_number: 'SN-7', sku: 'BOX' },
  { id: id(13), name: 'Aktivbox rechts', barcode: 'BOX-2', serial_number: 'SN-8', sku: 'BOX' },
]

/** Ersatz mit den Antwortformen von Bestand und Wartung. */
async function backend(page: Page, options: { outcome?: (row: Row) => Row | undefined; failSave?: () => boolean; role?: string } = {}) {
  const saved: Row[] = [], calls: Row[] = []
  await serve(page, ({ method, path, query, body }, reply) => {
    if (path === '/api/v1/equipment/match-codes') {
      const codes = body?.codes as string[]
      return reply.ok(codes.flatMap(code => DEVICES.filter(device => [device.barcode, device.serial_number, device.sku].some(value => value.toLowerCase() === code.toLowerCase())).map(device => ({ code, ...device, quantity_total: 1 }))))
    }
    if (path === '/api/v1/maintenance/echeck/import') {
      const rows = body?.rows as Row[], dry = body?.dry_run as boolean
      calls.push(body!)
      if (!dry && options.failSave?.()) return reply.fail(503, 'Der Dienst ist gerade nicht erreichbar.')
      return reply.ok(rows.map(row => {
        const special = options.outcome?.(row)
        if (special) return special
        const complete = row.result === 'failed' || (row.visual_inspection_ok === true && row.functional_test_ok === true)
        const known = saved.some(item => item.equipment_id === row.equipment_id && item.check_date === row.check_date)
        if (known) return { status: 'duplicate' }
        if (!dry) saved.push(row)
        return { status: dry ? 'ready' : 'saved', result: complete ? row.result : 'pending', hold_active: row.result === 'failed' }
      }))
    }
    if (path === '/api/v1/equipment' && method === 'GET') {
      const term = (query.get('search') ?? '').toLowerCase(), rows = DEVICES.filter(device => device.name.toLowerCase().includes(term))
      return reply.page(rows)
    }
    const device = DEVICES.find(item => path === `/api/v1/equipment/${item.id}`)
    if (device) return reply.ok(device)
  }, options.role)
  return { saved, calls }
}

const open = async (page: Page) => {
  await page.goto('/maintenance/import-echeck')
  await expect(page.getByRole('heading', { name: 'E-Checks importieren' })).toBeVisible()
}
const load = (page: Page, name: string, buffer: Buffer) => page.getByLabel('Datei des Messgeräts').setInputFiles({ name, mimeType: 'application/octet-stream', buffer })
const latin = (text: string) => Buffer.from(text, 'latin1')
const next = (page: Page) => page.getByRole('button', { name: 'Weiter zur Vorschau' }).click()
const confirm = (page: Page) => page.getByLabel(/Sicht- und Funktionsprüfung wurden/).check()
const button = (page: Page, name: string | RegExp) => page.getByRole('button', { name })

const CSV = `Prüfgerät Muster 100;;;;;;
;;;;;;
Gerätenummer;Prüfdatum;Ergebnis;Schutzleiterwiderstand [mΩ];Isolationswiderstand [MOhm];Ableitstrom [mA];Prüfer
KAB-1;05.10.2026;bestanden;120;>20;0,12;Petra Prüferin
KAB-2;06.10.2026;nicht bestanden;900;0,1;;Petra Prüferin
UNBEKANNT;06.10.2026;bestanden;100;>20;;Petra Prüferin
BOX;07.10.2026;bestanden;100;>20;;Petra Prüferin
KAB-1;31.02.2026;bestanden;100;>20;;Petra Prüferin
`.replace('mΩ', 'mOhm')

/** Kleines ZIP-Archiv, gepackt wie von Excel. */
function workbook(sheet: string, strings: string[]): Buffer {
  const main = 'xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"', rel = 'http://schemas.openxmlformats.org/officeDocument/2006/relationships'
  const files: Record<string, string> = {
    'xl/workbook.xml': `<workbook ${main} xmlns:r="${rel}"><sheets><sheet name="Alt" sheetId="1" state="hidden" r:id="rId9"/><sheet name="Messungen" sheetId="2" r:id="rId1"/></sheets></workbook>`,
    'xl/_rels/workbook.xml.rels': `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="${rel}/worksheet" Target="worksheets/sheet2.xml"/></Relationships>`,
    'xl/sharedStrings.xml': `<sst ${main}>${strings.map(text => `<si><t>${text}</t></si>`).join('')}</sst>`,
    'xl/worksheets/sheet2.xml': `<worksheet ${main}><sheetData>${sheet}</sheetData></worksheet>`,
  }
  const local: Buffer[] = [], central: Buffer[] = []
  let offset = 0
  for (const [name, text] of Object.entries(files)) {
    const raw = Buffer.from(text), packed = deflateRawSync(raw), title = Buffer.from(name), head = Buffer.alloc(30), entry = Buffer.alloc(46)
    head.writeUInt32LE(0x04034b50, 0); head.writeUInt16LE(8, 8); head.writeUInt32LE(crc32(raw), 14); head.writeUInt32LE(packed.length, 18); head.writeUInt32LE(raw.length, 22); head.writeUInt16LE(title.length, 26)
    entry.writeUInt32LE(0x02014b50, 0); head.copy(entry, 8, 6, 30); entry.writeUInt16LE(8, 10); entry.writeUInt32LE(crc32(raw), 16); entry.writeUInt32LE(packed.length, 20); entry.writeUInt32LE(raw.length, 24); entry.writeUInt16LE(title.length, 28); entry.writeUInt32LE(offset, 42)
    local.push(head, title, packed); central.push(entry, title); offset += 30 + title.length + packed.length
  }
  const directory = Buffer.concat(central), end = Buffer.alloc(22)
  end.writeUInt32LE(0x06054b50, 0); end.writeUInt16LE(4, 8); end.writeUInt16LE(4, 10); end.writeUInt32LE(directory.length, 12); end.writeUInt32LE(offset, 16)
  return Buffer.concat([...local, directory, end])
}

test('Messwerte, Ergebnisse und Daten werden streng gelesen', () => {
  expect(parseMeasurement('0,25', 'conductor', 'Ω')).toBe(0.25)
  expect(parseMeasurement('250 mΩ', 'conductor', 'Ω')).toBe(0.25)
  expect(parseMeasurement('> 20 MΩ', 'insulation', 'MΩ')).toBe(20)
  expect(parseMeasurement('1.234,5 kOhm', 'insulation', 'MΩ')).toBe(1.2345)
  expect(parseMeasurement('<0.1', 'leakage', 'mA')).toBe(0.1)
  expect(parseMeasurement('500 µA', 'leakage', 'mA')).toBe(0.5)
  for (const empty of ['', '-', '---', 'n.a.', 'N/A']) expect(parseMeasurement(empty, 'leakage', 'mA')).toBeUndefined()
  expect(() => parseMeasurement('<1', 'insulation', 'MΩ')).toThrow(/kein genauer Wert/)
  expect(() => parseMeasurement('>0,3', 'conductor', 'Ω')).toThrow(/kein genauer Wert/)
  expect(() => parseMeasurement('0,2 V', 'conductor', 'Ω')).toThrow(/nicht lesbar/)
  expect(() => parseMeasurement('-1', 'conductor', 'Ω')).toThrow(/nicht lesbar/)

  expect(['Bestanden', 'i.O.', 'PASS', 'ja'].map(parseResult)).toEqual(['passed', 'passed', 'passed', 'passed'])
  expect(['nicht bestanden', 'n.i.O.', 'Fail', 'Nein'].map(parseResult)).toEqual(['failed', 'failed', 'failed', 'failed'])
  expect(() => parseResult('vielleicht')).toThrow(/unbekannt/)

  expect(parseMoment('05.10.2026 14:07:33', 'dmy')).toEqual({ day: '2026-10-05', time: '14:07' })
  expect(parseMoment('2026-10-05T09:05:00', 'dmy')).toEqual({ day: '2026-10-05', time: '09:05' })
  expect(parseMoment('5.1.26', 'dmy')).toEqual({ day: '2026-01-05', time: '' })
  expect(parseMoment('46300.5', 'dmy')).toEqual({ day: '2026-10-05', time: '12:00' })
  expect(parseMoment('10/05/2026 2:07 PM', dayOrder(['10/05/2026', '10/25/2026']))).toEqual({ day: '2026-10-05', time: '14:07' })
  expect(parseMoment('10/05/2026', dayOrder(['10/05/2026']))).toEqual({ day: '2026-05-10', time: '' })
  expect(() => parseMoment('31.02.2026', 'dmy')).toThrow(/nicht lesbar/)
  expect(addMonths('2026-08-31', 6)).toBe('2027-02-28')
  expect(addMonths('2026-10-05', 12)).toBe('2027-10-05')
})

test('Überschriften und Einheiten werden erkannt, auch englische', () => {
  expect(guessMapping(['Appliance ID', 'Test Date', 'Overall Result', 'Earth Bond (Ω)', 'Insulation (MΩ)', 'Tested by'])).toEqual({ code: 0, date: 1, result: 2, conductor: 3, insulation: 4, inspector: 5 })
  expect(guessMapping(['Seriennummer', 'Datum', 'Ergebnis'])).toEqual({ code: 0, date: 1, result: 2 })
  const settings = suggest([['Firma', ''], [], ['ID', 'Prüfdatum', 'Ergebnis', 'RPE [mΩ]', 'RISO [MΩ]']])
  expect(settings.header).toBe(2)
  expect(settings.units).toMatchObject({ conductor: 'mΩ', insulation: 'MΩ' })
})

test('Datei zuordnen, prüfen und übernehmen; unklare Zeilen bleiben stehen', async ({ page }) => {
  const { saved, calls } = await backend(page)
  await open(page)
  await load(page, 'messung.csv', latin(CSV))
  await expect(page.getByLabel('Gerätenummer *')).toHaveValue('0')
  await expect(page.getByLabel('Einheit Schutzleiterwiderstand')).toHaveValue('mΩ')
  await confirm(page)
  await next(page)

  await expect(page.getByRole('tab')).toHaveText(['Zu prüfen (3)', 'Bereit (2)'])
  const unknown = page.getByRole('row', { name: /UNBEKANNT/ })
  await expect(unknown).toContainText('Kein Gerät mit dieser Nummer gefunden.')
  await expect(unknown).toContainText('Zeile 6')
  await expect(page.getByRole('row', { name: /BOX/ })).toContainText('Mehrere Geräte haben diese Nummer.')
  await expect(page.getByRole('row', { name: /KAB-1/ })).toContainText('Datum „31.02.2026“ ist nicht lesbar.')
  expect(calls.every(call => call.dry_run)).toBe(true)

  await page.getByRole('row', { name: /BOX/ }).getByRole('button', { name: 'Gerät wählen' }).click()
  await page.getByRole('dialog').getByRole('button', { name: /Aktivbox rechts/ }).click()
  await expect(page.getByRole('tab')).toHaveText(['Zu prüfen (2)', 'Bereit (3)'])
  await unknown.getByRole('button', { name: 'Gerät wählen' }).click()
  await page.getByRole('dialog').getByRole('combobox').selectOption(id(12))
  await page.getByRole('dialog').getByRole('button', { name: 'Gerät übernehmen' }).click()
  await expect(page.getByRole('tab')).toHaveText(['Zu prüfen (1)', 'Bereit (4)'])
  expect(saved).toHaveLength(0)

  await button(page, '4 Prüfungen übernehmen').click()
  await expect(page.getByText('4 Prüfungen übernommen.')).toBeVisible()
  await expect(page.getByText('1 Gerät ist nicht bestanden und für den Verleih gesperrt.')).toBeVisible()
  await expect(page.getByText('1 Zeile wurde nicht übernommen.')).toBeVisible()
  // Die neueste Prüfung zuerst.
  expect(saved.map(row => row.check_date)).toEqual(['2026-10-07', '2026-10-06', '2026-10-06', '2026-10-05'])
  expect(saved[3]).toEqual({
    equipment_id: id(10), check_date: '2026-10-05', check_time: '', next_check_date: '2027-10-05', result: 'passed', test_standard: 'vde_0702', performed_by: 'Petra Prüferin', measuring_device: '',
    visual_inspection_ok: true, functional_test_ok: true, protection_conductor_resistance: 0.12, insulation_resistance: 20, leakage_current: 0.12, notes: '',
  })
  // Die Bestätigung gilt nicht für ein durchgefallenes Gerät.
  expect(saved.find(row => row.result === 'failed')).not.toHaveProperty('visual_inspection_ok')

  // Dieselbe Datei noch einmal: Zuordnung bekannt, nichts wird doppelt gespeichert.
  await load(page, 'messung.csv', latin(CSV))
  await expect(page.getByText('Die Spalten sind vom letzten Mal bekannt.')).toBeVisible()
  await expect(page.getByRole('tab', { name: 'Schon vorhanden (2)' })).toBeVisible()
  await expect(button(page, /übernehmen$/)).toHaveCount(0)
})

test('Excel-Datei mit verstecktem Blatt, Excel-Datum und Leerzeile', async ({ page }) => {
  const { saved } = await backend(page)
  await open(page)
  const cell = (ref: string, value: number, shared = true) => `<c r="${ref}"${shared ? ' t="s"' : ''}><v>${value}</v></c>`
  const sheet = `<row r="2">${cell('A2', 0)}${cell('B2', 1)}${cell('C2', 2)}${cell('E2', 3)}</row><row r="4">${cell('A4', 4)}${cell('B4', 46300, false)}${cell('C4', 5)}${cell('E4', 0.2, false)}</row>`
  await load(page, 'messung.xlsx', workbook(sheet, ['Barcode', 'Datum', 'Bewertung', 'RPE', 'kab-1', 'i.O.']))
  await page.getByLabel('Name des Prüfers *').fill('Paul Prüfer')
  await confirm(page)
  await next(page)
  await expect(page.getByRole('row', { name: /Schuko-Verlängerung/ })).toContainText('Zeile 4')
  await button(page, '1 Prüfung übernehmen').click()
  await expect(page.getByText('1 Prüfung übernommen.')).toBeVisible()
  expect(saved[0]).toMatchObject({ equipment_id: id(10), check_date: '2026-10-05', performed_by: 'Paul Prüfer', protection_conductor_resistance: 0.2 })
})

test('Fehlende Zuordnung und fehlender Prüfer werden vor der Vorschau gemeldet', async ({ page }) => {
  const { calls } = await backend(page)
  await open(page)
  await load(page, 'leer.csv', Buffer.from('nur eine Zeile'))
  await expect(page.getByRole('alert')).toContainText('In der Datei stehen keine Daten.')
  await load(page, 'alt.xls', Buffer.from('x'))
  await expect(page.getByRole('alert')).toContainText('Bitte in Excel als .xlsx oder CSV speichern.')
  await load(page, 'kaputt.xlsx', Buffer.from('kein Archiv'))
  await expect(page.getByRole('alert')).toContainText('konnte nicht gelesen werden')
  await load(page, 'eigen.csv', Buffer.from('Spalte A;Datum;Ergebnis\nKAB-1;05.10.2026;ok'))
  await next(page)
  await expect(page.getByRole('alert')).toContainText('Bitte noch zuordnen: Gerätenummer.')
  await page.getByLabel('Gerätenummer *').selectOption({ label: 'Spalte A (KAB-1)' })
  await next(page)
  await expect(page.getByRole('alert')).toContainText('Bitte den Namen des Prüfers angeben.')
  await page.getByLabel('Name des Prüfers *').fill('Paul Prüfer')
  await next(page)
  // Ohne bestätigte Sichtprüfung gilt das Protokoll als unvollständig.
  await expect(page.getByRole('alert')).toContainText('1 Prüfung ist unvollständig')
  expect(calls).toHaveLength(1)
})

test('Gleicher Tag braucht eine Bestätigung, eine Ablehnung zeigt den Grund', async ({ page }) => {
  const { calls } = await backend(page, { outcome: row => row.equipment_id === id(10) ? { status: 'ready', result: 'passed', same_day: true } : row.equipment_id === id(11) ? { status: 'rejected', message: 'Prüfdatum liegt in der Zukunft.' } : undefined })
  await open(page)
  await load(page, 'tag.csv', Buffer.from('Gerätenummer;Datum;Ergebnis;Prüfer\nKAB-1;05.10.2026;ok;P\nKAB-2;05.10.2026;ok;P'))
  await next(page)
  await expect(page.getByRole('tab')).toHaveText(['Zu prüfen (2)'])
  await expect(page.getByRole('row', { name: /KAB-2/ })).toContainText('Prüfdatum liegt in der Zukunft.')
  await expect(button(page, /übernehmen$/)).toHaveCount(0)
  await page.getByLabel('Trotzdem übernehmen').click()
  await expect(page.getByRole('tab')).toHaveText(['Zu prüfen (1)', 'Bereit (1)'])
  await button(page, '1 Prüfung übernehmen').click()
  await expect.poll(() => calls.filter(call => !call.dry_run).map(call => (call.rows as Row[]).length)).toEqual([1])
})

test('Nach einem Abbruch geht es mit den restlichen Prüfungen weiter', async ({ page }) => {
  let fail = false, saves = 0
  const { saved } = await backend(page, { failSave: () => { saves++; return fail && saves === 2 } })
  await open(page)
  const rows = Array.from({ length: 30 }, (_, index) => `KAB-1;${String(index + 1).padStart(2, '0')}.09.2026;ok;P`)
  await load(page, 'viele.csv', Buffer.from(['Gerätenummer;Datum;Ergebnis;Prüfer', ...rows].join('\n')))
  await next(page)
  fail = true
  await button(page, '30 Prüfungen übernehmen').click()
  await expect(page.getByRole('alert').filter({ hasText: 'nicht erreichbar' })).toBeVisible()
  expect(saved).toHaveLength(25)
  await button(page, '5 Prüfungen übernehmen').click()
  await expect(page.getByText('30 Prüfungen übernommen.')).toBeVisible()
  expect(new Set(saved.map(row => row.check_date)).size).toBe(30)
})

test('Nur Verwaltung darf importieren', async ({ page }) => {
  await backend(page, { role: 'user' })
  await open(page)
  await expect(page.getByRole('alert')).toContainText('nur Administratoren und Manager')
  await expect(page.getByLabel('Datei des Messgeräts')).toHaveCount(0)
})

test('Auf dem Telefon ragt nichts über den Rand', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 812 })
  await backend(page)
  await open(page)
  const wide = () => page.evaluate(() => document.documentElement.scrollWidth - innerWidth)
  await load(page, 'messung.csv', latin(CSV))
  await expect(page.getByLabel('Gerätenummer *')).toBeVisible()
  expect(await wide()).toBeLessThanOrEqual(0)
  await page.screenshot({ path: test.info().outputPath('echeck-1.png'), fullPage: true })
  await next(page)
  await expect(page.getByRole('tab').first()).toBeVisible()
  expect(await wide()).toBeLessThanOrEqual(0)
  await page.screenshot({ path: test.info().outputPath('echeck-2.png'), fullPage: true })
})
