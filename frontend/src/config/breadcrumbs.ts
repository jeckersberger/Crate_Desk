import { SETTINGS_NAV_GROUPS } from './settingsNavigation'

export interface Breadcrumb {
  label: string
  /** Missing for steps without a page of their own. */
  href?: string
}

/** Pages by route; `:id` stands for any record. */
const PAGES: Record<string, string> = {
  '/dashboard': 'Übersicht',
  '/calendar': 'Kalender',
  '/disposition': 'Disposition',
  '/tasks': 'Aufgaben',
  '/equipment': 'Equipment',
  '/equipment/items': 'Geräte',
  '/equipment/types': 'Typen',
  '/equipment/labels': 'Etiketten',
  '/equipment/import': 'Import',
  '/equipment/timeline': 'Zeitleiste',
  '/equipment/bundles': 'Sets',
  '/equipment/prices': 'Preise',
  '/equipment/new': 'Neues Gerät',
  '/equipment/:id': 'Details',
  '/equipment/:id/edit': 'Bearbeiten',
  '/projects': 'Projekte',
  '/projects/new': 'Neues Projekt',
  '/projects/:id': 'Details',
  '/projects/:id/edit': 'Bearbeiten',
  '/shortages': 'Engpässe',
  '/invoices': 'Rechnungen',
  '/invoices/new': 'Neue Rechnung',
  '/invoices/dunning': 'Mahnungen',
  '/invoices/deposits': 'Kautionen',
  '/invoices/:id': 'Details',
  '/invoices/:id/edit': 'Bearbeiten',
  '/quotes': 'Angebote',
  '/quotes/new': 'Neues Angebot',
  '/quotes/:id': 'Details',
  '/quotes/:id/edit': 'Bearbeiten',
  '/banking': 'Bank',
  '/contacts': 'Kontakte',
  '/contacts/:id': 'Details',
  '/expenses': 'Ausgaben',
  '/transport': 'Transport',
  '/transport/tours/:id': 'Details',
  '/transport/vehicles/:id': 'Details',
  '/transport/new-tour': 'Neue Tour',
  '/transport/new-vehicle': 'Neues Fahrzeug',
  '/maintenance': 'Wartung',
  '/maintenance/tasks/:id': 'Details',
  '/maintenance/plans/:id': 'Details',
  '/maintenance/new-task': 'Neue Wartung',
  '/maintenance/new-echeck': 'Neue E-Prüfung',
  '/maintenance/import-echeck': 'E-Checks importieren',
  '/workshop': 'Werkstatt',
  '/crew': 'Crew',
  '/crew/new': 'Neues Crew-Mitglied',
  '/crew/availability': 'Verfügbarkeit',
  '/crew/:id': 'Details',
  '/my-assignments': 'Meine Einsätze',
  '/time-tracking': 'Zeiterfassung',
  '/documents': 'Dokumente',
  '/documents/new': 'Neues Dokument',
  '/documents/:id': 'Details',
  '/insurance': 'Versicherungen',
  '/insurance/claims/:id': 'Details',
  '/insurance/new-claim': 'Neuer Schadensfall',
  '/mail/inbox': 'Posteingang',
  '/mail/sent': 'Gesendet',
  '/mail/compose': 'Verfassen',
  '/reports': 'Auswertungen',
  '/scanner': 'Scanner',
  '/warehouse': 'Lager',
  '/warehouse/places': 'Lagerorte',
  '/warehouse/transfers': 'Lagertransfers',
  '/warehouse/flightcases': 'Flightcases',
  '/warehouse/flightcases/dispatches': 'Case-Ausgaben',
  '/warehouse/bookings': 'Lagerbuchungen',
  '/warehouse/cleaning': 'Reinigung',
  '/inventory': 'Inventur',
  '/settings': 'Einstellungen',
  '/ai': 'KI-Assistent',
  '/webshop': 'Webshop',
  '/webshop/bestellungen/:id': 'Details',
  '/webshop/angebot': 'Was steht im Shop',
  '/webshop/einstellungen': 'Einstellungen',
  '/workflows': 'Abläufe',
  '/federation': 'Partner & Zumietung',
  '/audit': 'Protokoll',
  '/setup-guide': 'Einrichtung und Hilfe',
  '/admin': 'Administration',
  '/profile': 'Profil',
  '/notifications': 'Benachrichtigungen',
  ...Object.fromEntries(SETTINGS_NAV_GROUPS.flatMap(group => group.items.map(item => [item.href, item.label]))),
}

/** Path steps that only group other pages. */
const GROUPS: Record<string, string> = {
  '/transport/tours': 'Touren',
  '/transport/vehicles': 'Fahrzeuge',
  '/maintenance/tasks': 'Aufgaben',
  '/maintenance/plans': 'Wartungspläne',
  '/insurance/claims': 'Schadensfälle',
  '/mail': 'E-Mail',
  '/webshop/bestellungen': 'Bestellungen',
}

/** German trail for a path; record IDs never appear in it. */
export function breadcrumbsFor(pathname: string): Breadcrumb[] {
  const trail: Breadcrumb[] = [{ label: 'Startseite', href: '/' }]
  const parts = pathname.split('/').filter(Boolean)
  if (parts.length === 0 || pathname === '/dashboard') return trail
  let route = ''
  let href = ''
  for (const part of parts) {
    href += `/${part}`
    const exact = `${route}/${part}`
    route = exact in PAGES || exact in GROUPS ? exact : `${route}/:id`
    if (route in PAGES) trail.push({ label: PAGES[route], href })
    else if (route in GROUPS) trail.push({ label: GROUPS[route] })
    else return [...trail, { label: 'Seite nicht gefunden' }]
  }
  return trail
}
