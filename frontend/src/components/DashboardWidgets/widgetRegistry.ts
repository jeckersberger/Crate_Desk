import { CalendarDays, FileClock, Gauge, History, LayoutDashboard, ListTodo, PackageOpen, PieChart, ReceiptText, TrendingUp, Undo2, Warehouse, Wrench, Zap } from 'lucide-react'
import { WidgetDefinition } from './types'
import { KPIWidget } from './widgets/KPIWidget'
import { RevenueChartWidget } from './widgets/RevenueChartWidget'
import { TodayWarehouseWidget } from './widgets/TodayWarehouseWidget'
import { LowStockWidget } from './widgets/LowStockWidget'
import { OverdueInvoicesWidget } from './widgets/OverdueInvoicesWidget'
import { UpcomingMaintenanceWidget } from './widgets/UpcomingMaintenanceWidget'
import { RecentActivityWidget } from './widgets/RecentActivityWidget'
import { QuickActionsWidget } from './widgets/QuickActionsWidget'
import { ProjectStatusWidget } from './widgets/ProjectStatusWidget'
import { EquipmentUtilizationWidget } from './widgets/EquipmentUtilizationWidget'
import { MyTasksWidget } from './widgets/MyTasksWidget'
import { OverdueReturnsWidget, UnbilledWidget } from './widgets/ReportWidgets'
import { CalendarWidget } from './widgets/CalendarWidget'

export const WIDGET_REGISTRY: WidgetDefinition[] = [
  {
    id: 'kpi',
    type: 'kpi',
    title: 'Bestand und Arbeit',
    description: 'Wichtige Kennzahlen auf einen Blick: Equipment, Projekte, Rechnungen',
    icon: LayoutDashboard,
    defaultSize: '2x1',
    component: KPIWidget,
  },
  {
    id: 'revenue-chart',
    type: 'revenue-chart',
    title: 'Umsatzentwicklung',
    description: 'Netto berechnete Beträge der letzten sechs Monate',
    icon: TrendingUp,
    defaultSize: '1x1',
    component: RevenueChartWidget,
    module: 'finance',
    visible: permissions => permissions.manage,
  },
  {
    id: 'quick-actions',
    type: 'quick-actions',
    title: 'Direkt starten',
    description: 'Häufige Aufgaben mit einem Klick öffnen',
    icon: Zap,
    defaultSize: '1x1',
    component: QuickActionsWidget,
  },
  {
    id: 'my-tasks',
    type: 'my-tasks',
    title: 'Meine Aufgaben',
    description: 'Was dir zugewiesen ist, nach Termin geordnet',
    icon: ListTodo,
    defaultSize: '1x1',
    component: MyTasksWidget,
    module: 'projects',
  },
  {
    id: 'today-warehouse',
    type: 'today-warehouse',
    title: 'Heute fällig',
    description: 'Projekte, die heute beginnen oder enden',
    icon: Warehouse,
    defaultSize: '1x1',
    component: TodayWarehouseWidget,
    module: 'projects',
  },
  {
    id: 'low-stock',
    type: 'low-stock',
    title: 'Unter Mindestbestand',
    description: 'Artikel, die nachbestellt oder aufgefüllt werden müssen',
    icon: PackageOpen,
    defaultSize: '1x1',
    component: LowStockWidget,
    module: 'warehouse',
  },
  {
    id: 'overdue-invoices',
    type: 'overdue-invoices',
    title: 'Überfällige Rechnungen',
    description: 'Anzahl und offener Betrag überfälliger Rechnungen',
    icon: ReceiptText,
    defaultSize: '1x1',
    component: OverdueInvoicesWidget,
    module: 'finance',
    visible: permissions => permissions.manage,
  },
  {
    id: 'unbilled-projects',
    type: 'unbilled-projects',
    title: 'Fertig, aber nicht abgerechnet',
    description: 'Beendete Projekte ohne vollständige Rechnung',
    icon: FileClock,
    defaultSize: '1x1',
    component: UnbilledWidget,
    module: 'finance',
    visible: permissions => permissions.manage,
  },
  {
    id: 'overdue-returns',
    type: 'overdue-returns',
    title: 'Rückgabe überfällig',
    description: 'Material, das nach dem Mietende noch draußen ist',
    icon: Undo2,
    defaultSize: '1x1',
    component: OverdueReturnsWidget,
    module: 'warehouse',
  },
  {
    id: 'upcoming-maintenance',
    type: 'upcoming-maintenance',
    title: 'Nächste Wartungen',
    description: 'Anstehende Equipment-Wartungen nach Priorität',
    icon: Wrench,
    defaultSize: '1x1',
    component: UpcomingMaintenanceWidget,
    module: 'workshop',
  },
  {
    id: 'recent-activity',
    type: 'recent-activity',
    title: 'Letzte Aktivitäten',
    description: 'Die letzten 10 Einträge aus dem Protokoll',
    icon: History,
    defaultSize: '2x1',
    component: RecentActivityWidget,
    visible: permissions => permissions.manage,
  },
  {
    id: 'project-status',
    type: 'project-status',
    title: 'Projektstatus',
    description: 'Verteilung der Projektstatus als Donut-Diagramm',
    icon: PieChart,
    defaultSize: '1x1',
    component: ProjectStatusWidget,
    module: 'projects',
  },
  {
    id: 'equipment-utilization',
    type: 'equipment-utilization',
    title: 'Equipment-Auslastung',
    description: 'Wie viel vom Bestand gerade außer Haus ist',
    icon: Gauge,
    defaultSize: '1x1',
    component: EquipmentUtilizationWidget,
    module: 'warehouse',
  },
  {
    id: 'calendar',
    type: 'calendar',
    title: 'Wochenkalender',
    description: 'Mini-Kalender mit Projekten dieser Woche',
    icon: CalendarDays,
    defaultSize: '2x1',
    component: CalendarWidget,
    module: 'projects',
  },
]

export function getWidgetDefinition(type: string): WidgetDefinition | undefined {
  return WIDGET_REGISTRY.find(w => w.type === type)
}
