// Deutsche Bezeichnungen für das Protokoll. Unbekannte Kennungen werden unverändert angezeigt.

export const AUDIT_ACTION_LABELS: Record<string, string> = {
  create: 'Angelegt', update: 'Geändert', delete: 'Gelöscht', execute: 'Ausgeführt', login: 'Angemeldet',
}

export const AUDIT_ENTITY_LABELS: Record<string, string> = {
  attachment: 'Anhang', branding: 'Firmenauftritt', banking: 'Bankabgleich', category: 'Kategorie', config: 'Einstellung', contact: 'Kontakt',
  crew: 'Crew', 'crew-booking-request': 'Crew-Anfrage', customer: 'Kunde', document: 'Dokument', dunning: 'Mahnwesen',
  equipment: 'Equipment', 'equipment-shop': 'Angebot im Webshop', 'equipment-bundle': 'Equipment-Set', 'equipment-type': 'Equipment-Typ', expense: 'Ausgabe',
  'expense-category': 'Ausgabenkategorie', 'federation-connection': 'Partnerverbindung', 'federation-partner': 'Partnerfirma', 'federation-request': 'Zumietung',
  'federation-loan': 'Leihe mit Partner', 'federation-lending': 'Freigabe für Partner',
  flightcase: 'Flightcase', 'flightcase-dispatch': 'Flightcase-Ausgabe', 'insurance-claim': 'Schadensfall', 'insurance-policy': 'Versicherungsvertrag',
  'inventory-check': 'Inventur', invoice: 'Rechnung', location: 'Lagerplatz', mail: 'E-Mail',
  'maintenance-schedule': 'Wartungsplan', 'maintenance-task': 'Wartungsauftrag', movement: 'Lagerbewegung',
  packlist: 'Packliste', 'price-rule': 'Preisregel', project: 'Projekt', quote: 'Angebot', rack: 'Regal',
  rental: 'Vermietung', reporting: 'Berichte', reservation: 'Reservierung', scanner: 'Scanner', session: 'Sitzung',
  'shared-listing': 'Partnerangebot', shop: 'Webshop', 'stock-count': 'Bestandszählung', 'stock-transfer': 'Umlagerung', system: 'System',
  task: 'Aufgabe', tenant: 'Firma', 'transport-order': 'Transportauftrag', user: 'Benutzer', vehicle: 'Fahrzeug', warehouse: 'Lager',
  'workflow-definition': 'Ablaufvorlage', 'workflow-instance': 'Ablauf', zone: 'Lagerzone', auth: 'Anmeldung',
}

/** Der ganze Pfad des Teilschritts oder sein letzter Teil. */
const STEP_LABELS: Record<string, string> = {
  accept: 'angenommen', archived: 'archiviert', account: 'Benutzerkonto verknüpft', action: 'Aktion', activate: 'aktiviert', approve: 'genehmigt',
  assignments: 'Einsatz', availability: 'Verfügbarkeit', 'availability-blocks': 'Sperrzeit', backup: 'Sicherung erstellt',
  backups: 'Sicherung', upload: 'Datei hochgeladen', cancel: 'storniert', checkin: 'Rückgabe', checkout: 'Ausgabe',
  'check-in': 'Eingestempelt', 'check-out': 'Ausgestempelt', checklist: 'Checkliste', checks: 'Prüfung', complete: 'abgeschlossen',
  condition: 'Zustand', 'confirm-match': 'Zuordnung bestätigt', 'convert-to-invoice': 'in Rechnung umgewandelt', copy: 'kopiert',
  costs: 'Kosten', 'create-commands': 'angelegt', 'delivery-proof': 'Liefernachweis', dismiss: 'verworfen', entries: 'Zeiteintrag',
  echeck: 'Elektroprüfung', equipment: 'Equipment', events: 'Ereignis', finalize: 'festgeschrieben', 'from-quote': 'aus Angebot', holds: 'Vormerkung',
  import: 'Import', layouts: 'Belegvorlage', logo: 'Logo', invite: 'eingeladen', items: 'Position', 'item-commands': 'Stück', 'location-commands': 'Lagerplatz',
  'mark-sent': 'als versendet markiert', messages: 'Nachricht', 'metadata-commands': 'Stammdaten', mileage: 'Kilometerstand',
  notes: 'Notiz', notify: 'Benachrichtigung', 'packing-commands': 'Packvorgang', 'packing-lifecycle-commands': 'Packstatus', 'project-commands': 'Projektzuordnung', packed: 'gepackt', paid: 'Zahltag eingetragen', partial: 'Teilrechnung', password: 'Passwort', payments: 'Zahlung',
  policy: 'Vertrag', profile: 'Profil', project: 'Projekt', qr: 'per QR-Code', qualifications: 'Qualifikation',
  receipts: 'Beleg', recurring: 'wiederkehrend', 'requirement-commands': 'Bedarf', reconcile: 'Mengenabgleich', reject: 'abgelehnt', reopen: 'wieder geöffnet', reset: 'zurückgesetzt', reverse: 'Zahlung storniert',
  'reset-password': 'Passwort zurückgesetzt', respond: 'Antwort', returned: 'Rückgabe', reversal: 'Stornorechnung',
  'revoke-others': 'andere Sitzungen abgemeldet', role: 'Rolle', send: 'versendet', 'send-reminder': 'Mahnung erstellt',
  sessions: 'Sitzung', share: 'Freigabelink', signature: 'Unterschrift', smtp: 'E-Mail-Versand', status: 'Status',
  'stock-commands': 'Bestand', templates: 'Vorlage', transfers: 'Umlagerung', sync: 'Abgleich', 'warehouse-commands': 'Lagerbuchung',
  changes: 'geändert', note: 'Notiz', shop: 'Freigabe für den Webshop',
  adopt: 'übernommen', 'adhoc-booking': 'Buchung ohne Projekt', 'auto-match': 'automatische Zuordnung', 'break-end': 'Pause beendet', 'break-start': 'Pause begonnen',
  bulk: 'mehrere Vorgänge', 'bulk-status': 'Status', check: 'nach Updates gesucht', commands: 'Buchung', config: 'Einstellung', 'create-items': 'Stück angelegt',
  current: 'Firmendaten', debtors: 'Debitorennummer', defaults: 'Voreinstellung', end: 'beendet', 'forgot-password': 'Passwort vergessen', 'from-template': 'aus Vorlage',
  movements: 'Bewegung', photos: 'Foto', 'qr-login': 'mit QR-Code', refresh: 'neu berechnet', register: 'Gerät angemeldet', resolve: 'geklärt', response: 'Antwort',
  rfid: 'RFID-Zuordnung', 'rfid-commands': 'RFID-Zuordnung', 'rfid-gate': 'RFID-Tor', ring: 'Klingeln', scan: 'Scan', settings: 'Einstellung', 'smtp-test': 'Test-E-Mail',
  'stock-counts': 'Zählung', 'stock-transfers': 'Umlagerung', update: 'Update angestoßen',
  disclosure: 'Auskunft über Personendaten', anonymization: 'Personendaten entfernt', anonymize: 'Personendaten entfernt',
  'two-factor': 'in zwei Schritten', 'two-factor/enable': 'zweiter Schritt eingeschaltet', 'two-factor/disable': 'zweiter Schritt ausgeschaltet',
  'two-factor/recovery-codes': 'neue Wiederherstellungscodes', 'two-factor/reset': 'zweiter Schritt zurückgesetzt',
  'two-factor/policy': 'Vorgabe zur Anmeldung in zwei Schritten',
}

// Nur hier gemeint, deshalb nicht in der gemeinsamen Liste.
const CONNECTION_STEPS: Record<string, string> = {
  invitations: 'Einladung erstellt', 'invitations/revoke': 'Einladung zurückgezogen', connect: 'verbunden', disconnect: 'getrennt', profile: 'eigene Angaben', 'profile/reset': 'neuer Schlüssel',
}

const LOAN_STEPS: Record<string, string> = {
  confirm: 'zugesagt', propose: 'Änderung vorgeschlagen', decline: 'abgelehnt', cancel: 'Zusage zurückgenommen', release: 'Reservierung aufgehoben', agree: 'Vorschlag angenommen',
  refuse: 'Vorschlag abgelehnt', change: 'Änderung angefragt', withdraw: 'zurückgezogen', end: 'beendet', brought_back: 'zurückgebracht',
  shares: 'Geräte', 'partners/terms': 'Bedingungen für einen Partner',
}

const DETAIL_LABELS: Record<string, string> = { label: 'Bezeichnung', status: 'Status' }

export const auditActionLabel = (action: string) => AUDIT_ACTION_LABELS[action] ?? action
// Lieferscheine und andere Vorgangsbelege entstehen über die Rechnungsadresse, sind aber keine Rechnungen.
const PAPERWORK_STEPS = new Set(['documents', 'layouts'])
const isDeposit = (type: string, step: string) => type === 'invoice' && step.split('/')[0] === 'deposits'
const DEPOSIT_STEPS: Record<string, string> = { deposits: '', 'deposits/movements': 'Buchung', 'deposits/movements/reverse': 'Buchung storniert' }
export const auditEntityLabel = (type: string, step = '') =>
  isDeposit(type, step) ? 'Kaution' : type === 'invoice' && PAPERWORK_STEPS.has(step) ? 'Beleg' : AUDIT_ENTITY_LABELS[type] ?? type
export const auditDetailLabel = (key: string) => DETAIL_LABELS[key] ?? key

export function auditStepLabel(entityType: string, step: string): string {
  if (!step) return ''
  // Bei Einstellungen ist der Schritt der Name des Werts, nicht ein Teilschritt.
  if (entityType === 'config') return step
  if (isDeposit(entityType, step)) return DEPOSIT_STEPS[step] ?? step
  if (entityType === 'invoice' && step === 'documents') return 'erstellt'
  if (entityType === 'federation-connection' && CONNECTION_STEPS[step]) return CONNECTION_STEPS[step]
  if (entityType.startsWith('federation-l') && LOAN_STEPS[step]) return LOAN_STEPS[step]
  return STEP_LABELS[step] ?? STEP_LABELS[step.split('/').pop() ?? ''] ?? step
}

/** Kurzer Satzteil wie "Geändert: Projekt, Status". */
export function auditSummary(entry: { action: string; entityType: string; step: string; details: Record<string, string> }): string {
  const step = auditStepLabel(entry.entityType, entry.step)
  return `${auditActionLabel(entry.action)}: ${auditEntityLabel(entry.entityType, entry.step)}${entry.details.label ? ` „${entry.details.label}“` : ''}${step ? `, ${step}` : ''}`
}

const PAGES: Record<string, string> = {
  project: '/projects', invoice: '/invoices', quote: '/quotes', equipment: '/equipment', crew: '/crew', document: '/documents',
  'transport-order': '/transport/tours', vehicle: '/transport/vehicles', 'maintenance-task': '/maintenance/tasks',
  'maintenance-schedule': '/maintenance/plans', 'insurance-claim': '/insurance/claims',
}

/** Seite des betroffenen Datensatzes; null, wenn es keine gibt oder er gelöscht wurde. */
export function auditLink(entry: { action: string; entityType: string; entityId: string | null; step: string }): string | null {
  const page = PAGES[entry.entityType]
  const removed = entry.action === 'delete' && !entry.step
  // Eine Kaution hat keine eigene Seite; ihre Kennung ist keine Rechnung.
  if (isDeposit(entry.entityType, entry.step)) return '/invoices/deposits'
  return page && entry.entityId && !removed ? `${page}/${entry.entityId}` : null
}
