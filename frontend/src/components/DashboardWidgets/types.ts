import type { ModuleId } from '../../config/modules'
import type { LucideIcon } from 'lucide-react'
import type { Permissions } from '../../services/roles'

export interface WidgetDefinition {
  id: string
  type: string
  title: string
  description: string
  icon: LucideIcon
  defaultSize: '1x1' | '2x1'
  component: React.ComponentType<WidgetProps>
  /** Baustein, zu dem die Kachel gehört; ohne Angabe immer sichtbar. */
  module?: ModuleId
  visible?: (permissions: Permissions) => boolean
}

export interface WidgetInstance {
  id: string
  type: string
  collapsed: boolean
}

export interface WidgetProps {
  widgetId: string
}

export interface DashboardLayout {
  widgets: WidgetInstance[]
  columns: 2 | 3
}

export const STORAGE_KEY = 'rentflow-dashboard-layout'
