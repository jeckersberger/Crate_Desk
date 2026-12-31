// i18n: aus – die Auskunft geht an die betroffene Person
import { api } from './api'
import { object } from './equipmentWire'
import { wireError, wirePage, wireRequest } from './moduleWire'
import { personalDataUrl, type PersonalDataTarget } from './personalData'

// Auskunft nach Art. 15 DSGVO. Gesammelt wird im Browser mit dem Zugang der angemeldeten
// Person; jeder Dienst prüft Rechte und Firma selbst.

export type Row = Record<string, unknown>
export interface DisclosureSection {
  title: string
  rows: Row[]
  /** Grund, aus dem dieser Teil fehlt oder unvollständig ist. */
  missing?: string
}
export interface Disclosure { name: string; createdAt: string; sections: DisclosureSection[]; notIncluded: string[] }

const MAX_PAGES = 50
/** Ohne Zeitraum liefert der Crew-Dienst nur die nächsten oder letzten 30 Tage. */
const ALWAYS = { from: '2000-01-01', to: '2099-12-31' }
const CONTACT_FIELDS = ['contact_name', 'contact_email', 'contact_phone']

const row = (raw: unknown): Row => { if (!object(raw)) throw new Error('Die Antwort des Servers ist unvollständig.'); return raw }
const rowsOf = (raw: unknown): Row[] => { if (raw == null) return []; if (!Array.isArray(raw)) throw new Error('Die Antwort des Servers ist unvollständig.'); return raw.map(row) }
const text = (value: unknown) => typeof value === 'string' ? value : ''
const same = (a: string, b: string) => a.trim() !== '' && a.trim().toLowerCase() === b.trim().toLowerCase()

type Part = Omit<DisclosureSection, 'title'>

/** Alle Seiten einer Liste; sehr lange Listen werden abgeschnitten und so gekennzeichnet. */
async function pages(url: string, params: Record<string, string> = {}): Promise<Part> {
  const found = new Map<string, Row>()
  for (let page = 1; page <= MAX_PAGES; page++) {
    const { rows, total } = await wirePage(url, 'Auskunft', row, { ...params, page, per_page: 100 })
    rows.forEach((entry, index) => found.set(text(entry.id) || `${page}-${index}`, entry))
    if (rows.length === 0 || page * 100 >= total) return { rows: [...found.values()] }
  }
  return { rows: [...found.values()], missing: `Es gibt mehr Einträge. Enthalten sind die ersten ${found.size}.` }
}
const plain = async (url: string, params?: Row): Promise<Row[]> => rowsOf((await api.get<unknown>(url, { params })).data)

async function section(title: string, load: () => Promise<Part>): Promise<DisclosureSection> {
  try { return { title, ...await load() } } catch (error) { return { title, rows: [], missing: wireError(error) } }
}

/** Ergänzende Angaben zu mehreren Projekten, höchstens vier Anfragen gleichzeitig. */
async function eachProject(projects: Row[], load: (id: string) => Promise<Row[]>): Promise<Part> {
  const queue = projects.map(project => text(project.id)), rows: Row[] = []
  await Promise.all(Array.from({ length: 4 }, async () => {
    for (let id = queue.shift(); id; id = queue.shift()) rows.push(...await load(id))
  }))
  return { rows }
}

const tasks = (customerId: string) => section('Aufgaben', async () => {
  const [open, done] = await Promise.all(['open', 'done'].map(view => pages('/api/v1/tasks', { view, customer_id: customerId })))
  return { rows: [...open.rows, ...done.rows], missing: open.missing ?? done.missing }
})

function persons(raw: unknown): DisclosureSection[] {
  const contacts = rowsOf(raw)
  return [
    { title: 'Ansprechpartner', rows: contacts.map(contact => Object.fromEntries(Object.entries(contact).filter(([key]) => key !== 'note_entries'))) },
    { title: 'Gesprächsnotizen', rows: contacts.flatMap(contact => rowsOf(contact.note_entries).map(note => ({ person: `${text(contact.first_name)} ${text(contact.last_name)}`.trim(), ...note }))) },
  ]
}

const COMMON_GAPS = [
  'Inhalt von Dokumenten, Bildern und anderen hochgeladenen Dateien',
  'Bereits verschickte E-Mails und Benachrichtigungen',
  'Unterschriften, Empfängernamen und Fotos in Liefernachweisen',
  'Freitexte in Versicherungsfällen, Wartungsaufträgen und Abläufen',
  'Datensicherungen',
]

async function customerSections(target: PersonalDataTarget, base: Row): Promise<DisclosureSection[]> {
  const filter = { customer_id: target.id }
  const projects = await section('Projekte', () => pages('/api/v1/projects/', filter))
  return [
    { title: 'Kunde', rows: [row(base.customer)] }, ...persons(base.contacts), { title: 'Bestellungen im Webshop', rows: rowsOf(base.shop_orders) }, projects,
    ...await Promise.all([
      tasks(target.id),
      // Der öffentliche Link ist ein Zugang zum Angebot und gehört in keine Datei.
      section('Angebote', async () => { const quotes = await pages('/api/v1/quotes/', filter); return { ...quotes, rows: quotes.rows.map(({ public_token: _, ...quote }) => quote) } }),
      section('Rechnungen', () => pages('/api/v1/invoices/', filter)),
      section('Kautionen', () => pages('/api/v1/invoices/deposits', filter)),
      section('Transporte zu diesen Projekten', () => eachProject(projects.rows, async id => (await pages('/api/v1/transport-orders', { project_id: id })).rows)),
      section('Dateien zu diesen Projekten (nur Namen)', () => eachProject(projects.rows, id => plain('/api/v1/attachments', { reference_type: 'project', reference_id: id }))),
    ]),
  ]
}

async function contactSections(target: Extract<PersonalDataTarget, { kind: 'contact' }>, base: Row): Promise<DisclosureSection[]> {
  return [...persons(base.contacts), await section('Als Ansprechpartner in Projekten', async () => {
    const found = await pages('/api/v1/projects/', { customer_id: target.customerId })
    const named = found.rows.filter(project => same(text(project.contact_name), target.name) || same(text(project.contact_email), target.email))
    return { ...found, rows: named.map(project => Object.fromEntries(['id', 'name', 'project_number', ...CONTACT_FIELDS].map(key => [key, project[key]]))) }
  })]
}

async function userSections(target: PersonalDataTarget, base: Row): Promise<DisclosureSection[]> {
  const account: DisclosureSection[] = [
    { title: 'Benutzerkonto', rows: [{ ...row(base.user), ...(base.two_factor_since ? { two_factor_since: base.two_factor_since } : {}) }] },
    { title: 'Anmeldungen', rows: rowsOf(base.sessions) }, { title: 'Einladungen', rows: rowsOf(base.invitations) },
  ]
  const crew = await section('Crew-Eintrag', async () => ({ rows: (await plain('/api/v1/crew')).filter(member => member.user_id === target.id) }))
  const member = text(crew.rows[0]?.id)
  const of = (title: string, load: () => Promise<Row[]>) => section(title, async () => ({ rows: await load() }))
  return [
    ...account, crew,
    ...await Promise.all([
      ...(member ? [
        of('Einsätze', () => plain(`/api/v1/crew/${member}/assignments`)),
        of('Einsatzanfragen', async () => (await plain('/api/v1/crew-booking-requests')).filter(entry => entry.crew_member_id === member)),
        of('Qualifikationen', () => plain(`/api/v1/crew/${member}/qualifications`)),
        of('Verfügbarkeiten', () => plain(`/api/v1/crew/${member}/availability`, ALWAYS)),
        of('Sperrzeiten', () => plain(`/api/v1/crew/${member}/availability-blocks`, ALWAYS)),
        of('Arbeitszeiten', () => plain('/api/v1/crew/time-tracking/entries', { member_id: member, ...ALWAYS })),
      ] : []),
      section('Aufgaben', async () => {
        const [open, done] = await Promise.all(['open', 'done'].map(view => pages('/api/v1/tasks', { view })))
        const own = [...open.rows, ...done.rows].filter(task => [task.assignee_id, task.created_by, task.completed_by].includes(target.id))
        return { rows: own, missing: open.missing ?? done.missing ? 'Durchsucht wurden nur die neuesten Aufgaben.' : undefined }
      }),
      section('Änderungsprotokoll', () => pages('/api/v1/audit-logs', { user_id: target.id })),
    ]),
  ]
}

/** Ohne die Stammdaten gibt es keine Auskunft; jeder andere fehlende Teil wird benannt. */
export async function collectDisclosure(target: PersonalDataTarget): Promise<Disclosure> {
  const base = await wireRequest('post', `${personalDataUrl(target)}/disclosure`, row)
  const sections = target.kind === 'customer' ? await customerSections(target, base)
    : target.kind === 'contact' ? await contactSections(target, base) : await userSections(target, base)
  return {
    name: target.name, createdAt: new Date().toISOString(), sections,
    notIncluded: target.kind === 'user' ? [...COMMON_GAPS, 'Name in Unterschriften, Prüfnachweisen und Übergabeprotokollen']
      : target.kind === 'contact' ? [...COMMON_GAPS, 'Nennung in Angeboten, Rechnungen und anderen Belegen des Kunden']
      : [...COMMON_GAPS, 'Ältere Belege, die noch nicht mit dem Kunden verknüpft sind'],
  }
}
