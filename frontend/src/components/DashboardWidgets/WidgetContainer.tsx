import { ArrowDown, ArrowUp, ChevronDown, X, type LucideIcon } from 'lucide-react'
import './DashboardWidgets.scss'

interface WidgetContainerProps {
  title: string
  icon: LucideIcon
  /** Ohne eigenen Rahmen, solange nicht angepasst wird. */
  bare?: boolean
  editing: boolean
  collapsed: boolean
  onToggleCollapse: () => void
  onRemove: () => void
  onMoveUp?: () => void
  onMoveDown?: () => void
  children: React.ReactNode
}

export function WidgetContainer({ title, icon: Icon, bare, editing, collapsed, onToggleCollapse, onRemove, onMoveUp, onMoveDown, children }: WidgetContainerProps) {
  if (bare && !editing && !collapsed) return <section aria-label={title}>{children}</section>
  const toggle = collapsed ? 'Aufklappen' : 'Einklappen'
  return (
    <section className={`widget-container ${collapsed ? 'widget-container--collapsed' : ''}`} aria-label={title}>
      <div className="widget-container__header">
        <Icon className="widget-container__icon" size={16} aria-hidden="true" />
        <h2 className="widget-container__title">{title}</h2>
        {(editing || collapsed) && (
          <div className="widget-container__actions">
            {editing && <button type="button" title="Nach vorn" aria-label="Nach vorn" disabled={!onMoveUp} onClick={onMoveUp}><ArrowUp size={16} aria-hidden="true" /></button>}
            {editing && <button type="button" title="Nach hinten" aria-label="Nach hinten" disabled={!onMoveDown} onClick={onMoveDown}><ArrowDown size={16} aria-hidden="true" /></button>}
            <button type="button" title={toggle} aria-label={toggle} aria-expanded={!collapsed} onClick={onToggleCollapse}><ChevronDown size={16} aria-hidden="true" /></button>
            {editing && <button type="button" title="Entfernen" aria-label="Entfernen" onClick={onRemove}><X size={16} aria-hidden="true" /></button>}
          </div>
        )}
      </div>
      {!collapsed && <div className="widget-container__body">{children}</div>}
    </section>
  )
}
