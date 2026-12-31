import type { ModuleId } from '../../config/modules'
import { equipmentApi, projectApi } from '../../services/api'
import { backupCopyApi } from '../../services/backupCopy'
import { backupApi } from '../../services/backups'
import { companyLogo } from '../../services/companyLogo'
import { configValues } from '../../services/configValues'
import { customersApi } from '../../services/customers'
import { invoicesApi, quotesApi } from '../../services/invoices'
import { wirePage } from '../../services/moduleWire'
import type { Permissions } from '../../services/roles'
import { routeApi } from '../../services/route'
import { scannerDevices } from '../../services/scannerDevices'
import { smtpOwner, smtpSettings } from '../../services/smtpSettings'
import { tasksApi } from '../../services/tasks'
import { tenantApi } from '../../services/tenant'
import { asObject, asText } from '../Settings/configObject'

export type StepGroup = 'company' | 'warehouse' | 'order' | 'extra'
export const STEP_GROUP_LABELS: Record<StepGroup, string> = {
  company: 'Firma', warehouse: 'Lager', order: 'Der erste Auftrag', extra: 'Wenn Sie es brauchen',
}

export interface SetupStep {
  id: string
  group: StepGroup
  title: string
  /** Wozu der Schritt gut ist, in einem Satz. */
  why: string
  href: string
  action: string
  module?: ModuleId
  visible?: (permissions: Permissions) => boolean
  /** Ist der Schritt erledigt? Wird aus den vorhandenen Daten gelesen, niemand hakt etwas ab. */
  check: () => Promise<boolean>
}

const admin = (permissions: Permissions) => permissions.admin
const manage = (permissions: Permissions) => permissions.manage
const filled = (...values: string[]) => values.every(value => value.trim() !== '')

async function companyComplete() {
  const [tenant, raw] = await Promise.all([tenantApi.current(), configValues.get('company.details')]), details = asObject(raw)
  return filled(tenant.name, tenant.address_street, tenant.address_zip, tenant.address_city) && (filled(asText(details.tax_number)) || filled(asText(details.vat_id)))
}
async function documentsStarted() {
  const [quotes, invoices] = await Promise.all([quotesApi.list({}, 1, 1), invoicesApi.list({}, 1, 1)])
  return quotes.total + invoices.total > 0
}

export const SETUP_STEPS: SetupStep[] = [
  { id: 'company', group: 'company', title: 'Firmendaten und Steuernummer', why: 'Ohne Anschrift und Steuernummer oder USt-IdNr. lässt sich keine Rechnung abschließen.', href: '/settings/company', action: 'Firmendaten eintragen', visible: admin, check: companyComplete },
  { id: 'tax', group: 'company', title: 'Umsatzsteuer festlegen', why: 'Einmal entscheiden und speichern, ob die Kleinunternehmerregelung gilt. Danach stimmen die Steuern auf allen Belegen.', href: '/settings/tax-exemption', action: 'Regelung wählen', module: 'finance', visible: admin, check: async () => typeof asObject(await configValues.get('finance.kleinunternehmer')).enabled === 'boolean' },
  { id: 'bank', group: 'company', title: 'Bankverbindung', why: 'Steht auf Ihren Rechnungen, damit Kunden bezahlen können.', href: '/settings/bank-details', action: 'Bankdaten eintragen', module: 'finance', visible: admin, check: async () => filled(asText(asObject(await configValues.get('finance.bank_details')).iban)) },
  { id: 'mail', group: 'company', title: 'E-Mail-Versand', why: 'Damit gehen Angebote, Rechnungen und Passwort-Links direkt aus CrateDesk hinaus.', href: '/settings/email', action: 'E-Mail einrichten', visible: admin, check: async () => (await smtpSettings.get(smtpOwner())).configured },
  { id: 'backup', group: 'company', title: 'Tägliche Sicherung', why: 'Erledigt, sobald die erste automatische Sicherung geklappt hat.', href: '/settings/backups', action: 'Sicherungen ansehen', visible: admin, check: async () => { const schedule = await backupApi.schedule(); return schedule.enabled && !!schedule.last_success_at } },
  { id: 'backup-copy', group: 'company', title: 'Zweiter Ort für Sicherungen', why: 'Ein NAS oder Online-Speicher schützt Ihre Daten, falls der Server kaputtgeht oder gestohlen wird.', href: '/settings/backups', action: 'Speicherort einrichten', visible: admin, check: async () => !!(await backupCopyApi.get()).last_success_at },
  { id: 'places', group: 'warehouse', title: 'Lagerorte', why: 'Lager, Bereiche und Plätze anlegen, damit jeder weiß, wo etwas liegt.', href: '/warehouse/places', action: 'Lagerorte anlegen', module: 'warehouse', visible: manage, check: async () => (await wirePage('/api/v1/locations', 'Lagerorte', raw => raw, { page: 1, per_page: 1 })).total > 0 },
  { id: 'equipment', group: 'warehouse', title: 'Geräte', why: 'Einzeln anlegen oder eine vorhandene Liste als CSV-Datei einlesen.', href: '/equipment/import', action: 'Geräte einlesen', module: 'warehouse', visible: manage, check: async () => (await equipmentApi.list({ limit: 1 })).total > 0 },
  { id: 'customer', group: 'order', title: 'Erster Kunde', why: 'Name und Anschrift stehen dann automatisch auf Angebot und Rechnung.', href: '/contacts', action: 'Kontakt anlegen', visible: manage, check: async () => (await customersApi.list({}, 1, 1)).total > 0 },
  { id: 'project', group: 'order', title: 'Erstes Projekt', why: 'Im Projekt laufen Termine, Material, Crew und Belege zusammen.', href: '/projects/new', action: 'Projekt anlegen', module: 'projects', visible: manage, check: async () => (await projectApi.counts()).all > 0 },
  { id: 'document', group: 'order', title: 'Erstes Angebot', why: 'Aus dem angenommenen Angebot wird mit einem Klick eine Rechnung.', href: '/quotes/new', action: 'Angebot schreiben', module: 'finance', visible: manage, check: documentsStarted },
  { id: 'logo', group: 'extra', title: 'Logo und Aussehen der Belege', why: 'Logo, Farben, Texte und Anordnung für Angebote und Rechnungen.', href: '/settings/document-layouts', action: 'Belege gestalten', module: 'finance', visible: manage, check: async () => (await companyLogo.load()) !== null },
  { id: 'team', group: 'extra', title: 'Weitere Benutzer', why: 'Jede Person bekommt ein eigenes Konto mit passenden Rechten.', href: '/settings/users', action: 'Benutzer anlegen', visible: manage, check: async () => (await tasksApi.people()).length > 1 },
  { id: 'scanner', group: 'extra', title: 'Scanner oder Handy koppeln', why: 'Die Scanner-App meldet sich mit einem QR-Code an.', href: '/settings/scanner-devices', action: 'Gerät koppeln', module: 'warehouse', visible: manage, check: async () => (await scannerDevices.list()).length > 0 },
  { id: 'route', group: 'extra', title: 'Routenplanung', why: 'Berechnet Kilometer und Fahrtpreis aus Firmen- und Lieferadresse.', href: '/settings/route-planning', action: 'Routenplanung einrichten', module: 'team', visible: admin, check: async () => (await routeApi.settings()).configured },
]
