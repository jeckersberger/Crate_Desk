import { AlertTriangle, Euro, FileText, FolderKanban, Layers, LifeBuoy, Package, Plus, Receipt, ScrollText, Settings, Shapes, Tag, Users, type LucideIcon } from 'lucide-react'
import { NAV_LINKS } from '../../config/modules'

// Seiten ohne eigenen Menüpunkt und Treffer aus der Suche.
const PAGES: Record<string, LucideIcon> = {
  '/equipment/bundles': Layers, '/equipment/prices': Euro, '/equipment/types': Shapes, '/equipment/labels': Tag, '/shortages': AlertTriangle,
  '/setup-guide': LifeBuoy, '/audit': ScrollText, '/settings': Settings,
}
const AREAS: Record<string, LucideIcon> = { equipment: Package, projekte: FolderKanban, kontakte: Users, rechnungen: Receipt }

/** Dasselbe Zeichen wie im Menü, damit man Seiten wiedererkennt. */
export function ItemIcon({ item }: { item: { path: string; category: string } }) {
  const path = item.path.split('?')[0]
  const Icon = PAGES[path] ?? AREAS[item.category] ?? NAV_LINKS.find(link => link.href === path)?.icon ?? (item.category === 'aktionen' ? Plus : FileText)
  return <Icon size={16} aria-hidden="true" />
}
