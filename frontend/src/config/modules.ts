import {
  BarChart3, Bot, Boxes, CalendarCheck, CalendarDays, ClipboardList, Clock, Contact, FileText, FolderKanban, GitBranch, Globe, Hammer, Inbox, Landmark, LayoutDashboard, ListTodo,
  Package, Receipt, ScanLine, ScrollText, ShieldAlert, ShoppingCart, Tags, Truck, Users, Wallet, Wrench, type LucideIcon,
} from 'lucide-react'
import type { Permissions } from '../services/roles'

export type ModuleId = 'warehouse' | 'projects' | 'finance' | 'team' | 'communication' | 'workshop' | 'ai' | 'federation' | 'webshop'
export interface ModuleDefinition { id: ModuleId; name: string; description: string; icon: LucideIcon; recommended: boolean; /** Hidden until someone switches it on, even if modules were never configured. */ optIn?: boolean }

export const MODULES: ModuleDefinition[] = [
  { id: 'warehouse', name: 'Lagerverwaltung', description: 'Equipment, Scanner und Lager', icon: Package, recommended: true },
  { id: 'projects', name: 'Projektverwaltung', description: 'Projekte, Kalender und Disposition', icon: FolderKanban, recommended: true },
  { id: 'finance', name: 'Finanzen', description: 'Rechnungen, Angebote, Ausgaben und Bank', icon: Receipt, recommended: true },
  { id: 'team', name: 'Personalverwaltung', description: 'Crew, Zeiterfassung und Transport', icon: Users, recommended: false },
  { id: 'communication', name: 'Kommunikation', description: 'E-Mail-Eingang und -Ausgang', icon: Inbox, recommended: false },
  { id: 'workshop', name: 'Werkstatt', description: 'Reparaturen, Wartung und Prüfungen', icon: Wrench, recommended: false },
  { id: 'ai', name: 'KI-Assistent', description: 'Textentwürfe, Packvorschläge und Hinweise', icon: Bot, recommended: false },
  { id: 'federation', name: 'Partner & Zumietung', description: 'Firmen verbinden, Geräte und Personal zumieten', icon: Globe, recommended: false },
  { id: 'webshop', name: 'Webshop', description: 'Kunden sehen online, was es zu mieten gibt, und bestellen', icon: ShoppingCart, recommended: false, optIn: true },
]

/** What is visible as long as nobody has chosen modules. */
export const DEFAULT_MODULES = MODULES.filter(module => !module.optIn).map(module => module.id)

const managers = (permissions: Permissions) => permissions.manage

export interface NavLink {
  label: string
  href: string
  icon: LucideIcon
  module?: ModuleId
  visible?: (permissions: Permissions) => boolean
  /** Gemeinsamer Pfad des Bereichs, falls er von der Startseite abweicht. */
  activePath?: string
  badge?: 'invoices' | 'mail' | 'stock'
}
export interface NavGroup { id: string; label?: string; /** Von Anfang an aufgeklappt. */ open: boolean; links: NavLink[] }

/** Navigation, nach Arbeitsbereichen geordnet. Dienste prüfen die Rechte zusätzlich selbst. */
export const NAV_GROUPS: NavGroup[] = [
  { id: 'today', open: true, links: [
    { label: 'Übersicht', href: '/', icon: LayoutDashboard },
    { label: 'Kalender', href: '/calendar', icon: CalendarDays, module: 'projects' },
    { label: 'Aufgaben', href: '/tasks', icon: ListTodo, module: 'projects' },
    { label: 'E-Mail', href: '/mail/inbox', activePath: '/mail', icon: Inbox, module: 'communication', badge: 'mail' },
  ] },
  { id: 'jobs', label: 'Aufträge', open: true, links: [
    { label: 'Projekte', href: '/projects', icon: FolderKanban, module: 'projects' },
    { label: 'Angebote', href: '/quotes', icon: Tags, module: 'finance', visible: managers },
    { label: 'Disposition', href: '/disposition', icon: ClipboardList, module: 'projects' },
    { label: 'Kontakte', href: '/contacts', icon: Users },
    { label: 'Partner & Zumietung', href: '/federation', icon: Globe, module: 'federation' },
    { label: 'Webshop', href: '/webshop', icon: ShoppingCart, module: 'webshop', visible: managers },
  ] },
  { id: 'stock', label: 'Technik und Lager', open: true, links: [
    { label: 'Equipment', href: '/equipment', icon: Package, module: 'warehouse' },
    { label: 'Lager', href: '/warehouse', icon: Boxes, module: 'warehouse', badge: 'stock' },
    { label: 'Scanner', href: '/scanner', icon: ScanLine, module: 'warehouse' },
    { label: 'Werkstatt', href: '/workshop', icon: Hammer, module: 'workshop' },
    { label: 'Wartung', href: '/maintenance', icon: Wrench, module: 'workshop' },
  ] },
  { id: 'finance', label: 'Finanzen', open: true, links: [
    { label: 'Rechnungen', href: '/invoices', icon: Receipt, module: 'finance', visible: managers, badge: 'invoices' },
    { label: 'Ausgaben', href: '/expenses', icon: Wallet, module: 'finance', visible: managers },
    { label: 'Bank', href: '/banking', icon: Landmark, module: 'finance', visible: managers },
    { label: 'Auswertungen', href: '/reports', icon: BarChart3 },
  ] },
  { id: 'team', label: 'Team und Fahrten', open: false, links: [
    { label: 'Crew', href: '/crew', icon: Contact, module: 'team' },
    { label: 'Meine Einsätze', href: '/my-assignments', icon: CalendarCheck, module: 'team' },
    { label: 'Zeiterfassung', href: '/time-tracking', icon: Clock, module: 'team' },
    { label: 'Transport', href: '/transport', icon: Truck, module: 'team' },
  ] },
  { id: 'office', label: 'Büro', open: false, links: [
    { label: 'Dokumente', href: '/documents', icon: FileText },
    { label: 'Versicherungen', href: '/insurance', icon: ShieldAlert },
    { label: 'KI-Assistent', href: '/ai', icon: Bot, module: 'ai' },
    { label: 'Abläufe', href: '/workflows', icon: GitBranch },
    { label: 'Protokoll', href: '/audit', icon: ScrollText, visible: managers },
  ] },
]

export const NAV_LINKS = NAV_GROUPS.flatMap(group => group.links)
