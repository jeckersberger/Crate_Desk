import { Bell, Blocks, Building2, CreditCard, Database, Download, Factory, Globe, Landmark, Mail, Mailbox, Palette, Route, Scale, ScrollText, ShieldCheck, Smartphone, Tags, Users, type LucideIcon } from 'lucide-react'

export interface SettingsNavItem { label: string; href: string; icon: LucideIcon }
export interface SettingsNavGroup { label: string; items: SettingsNavItem[] }

export const SETTINGS_NAV_GROUPS: SettingsNavGroup[] = [
  { label: 'Firma', items: [
    { label: 'Firmendaten', href: '/settings/company', icon: Building2 },
    { label: 'Branche', href: '/settings/industry', icon: Factory },
    { label: 'Belege gestalten', href: '/settings/document-layouts', icon: Palette },
    { label: 'Bankdaten', href: '/settings/bank-details', icon: Landmark },
    { label: 'AGB', href: '/settings/terms-conditions', icon: ScrollText },
    { label: 'Kategorien', href: '/settings/categories', icon: Tags },
  ] },
  { label: 'Finanzen', items: [
    { label: 'Kleinunternehmer', href: '/settings/tax-exemption', icon: Scale },
    { label: 'Zahlungsbedingungen', href: '/settings/payment-terms', icon: CreditCard },
  ] },
  { label: 'Benutzer', items: [
    { label: 'Benutzer', href: '/settings/users', icon: Users },
    { label: 'Rollen', href: '/settings/roles', icon: ShieldCheck },
  ] },
  { label: 'System', items: [
    { label: 'E-Mail (SMTP)', href: '/settings/email', icon: Mail },
    { label: 'E-Mail-Konten', href: '/settings/email-accounts', icon: Mailbox },
    { label: 'Benachrichtigungen', href: '/settings/notifications', icon: Bell },
    { label: 'Routenplanung', href: '/settings/route-planning', icon: Route },
    { label: 'Module', href: '/settings/modules', icon: Blocks },
    { label: 'Scanner-Geräte', href: '/settings/scanner-devices', icon: Smartphone },
    { label: 'Sprache', href: '/settings/locale', icon: Globe },
    { label: 'Backups', href: '/settings/backups', icon: Database },
    { label: 'Softwareversion', href: '/settings/update', icon: Download },
  ] },
]
