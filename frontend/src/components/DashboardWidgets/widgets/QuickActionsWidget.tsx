import { CalendarDays, FolderPlus, PackagePlus, ReceiptText, ScanLine, Truck, Warehouse, Wrench, type LucideIcon } from 'lucide-react'
import { Link } from 'react-router-dom'
import type { ModuleId } from '../../../config/modules'
import { usePermissions } from '../../../services/roles'
import { useModuleVisible } from '../../../stores/moduleStore'

const ACTIONS: { icon: LucideIcon; label: string; path: string; module: ModuleId; manage: boolean }[] = [
  { icon: PackagePlus, label: 'Gerät anlegen', path: '/equipment/new', module: 'warehouse', manage: true },
  { icon: FolderPlus, label: 'Projekt anlegen', path: '/projects/new', module: 'projects', manage: true },
  { icon: ReceiptText, label: 'Rechnung schreiben', path: '/invoices/new', module: 'finance', manage: true },
  { icon: ScanLine, label: 'Scanner öffnen', path: '/scanner', module: 'warehouse', manage: false },
  { icon: Warehouse, label: 'Lager öffnen', path: '/warehouse', module: 'warehouse', manage: false },
  { icon: CalendarDays, label: 'Kalender öffnen', path: '/calendar', module: 'projects', manage: false },
  { icon: Truck, label: 'Transport öffnen', path: '/transport', module: 'team', manage: false },
  { icon: Wrench, label: 'Wartung prüfen', path: '/maintenance', module: 'workshop', manage: false },
]

export function QuickActionsWidget() {
  const { manage } = usePermissions()
  const visible = useModuleVisible()
  return (
    <div className="quick-actions quick-actions--wide">
      {ACTIONS.filter(action => visible(action.module) && (manage || !action.manage)).map(action => (
        <Link key={action.path} className="quick-action-btn" to={action.path}>
          <action.icon className="quick-action-icon" size={18} aria-hidden="true" />
          <span className="quick-action-text">{action.label}</span>
        </Link>
      ))}
    </div>
  )
}
