import { useState } from 'react'
import { Plus, RotateCcw } from 'lucide-react'
import { WidgetContainer } from './WidgetContainer'
import { WidgetPicker } from './WidgetPicker'
import { WIDGET_REGISTRY } from './widgetRegistry'
import { WidgetInstance, STORAGE_KEY } from './types'
import { usePermissions } from '../../services/roles'
import { useModuleVisible } from '../../stores/moduleStore'
import './DashboardWidgets.scss'

// Zuerst die Arbeit von heute, dann was liegen geblieben ist, zuletzt der Rückblick.
const DEFAULT_WIDGETS: WidgetInstance[] = ['today-warehouse', 'my-tasks', 'quick-actions', 'kpi', 'overdue-returns', 'low-stock', 'overdue-invoices', 'revenue-chart', 'recent-activity']
  .map(type => ({ id: `w-${type}`, type, collapsed: false }))

function loadLayout(): WidgetInstance[] {
  try {
    const saved: unknown = JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null')
    if (Array.isArray(saved) && saved.length > 0) return saved
  } catch { /* Eine unlesbare Anordnung zählt wie keine. */ }
  return DEFAULT_WIDGETS
}

function saveLayout(widgets: WidgetInstance[]) {
  try { localStorage.setItem(STORAGE_KEY, JSON.stringify(widgets)) } catch { /* Ohne Speicher gilt sie bis zum Neuladen. */ }
}

export function WidgetGrid({ editing }: { editing: boolean }) {
  const [widgets, setWidgets] = useState<WidgetInstance[]>(loadLayout)
  const [pickerOpen, setPickerOpen] = useState(false)
  const permissions = usePermissions(), moduleVisible = useModuleVisible()
  const available = WIDGET_REGISTRY.filter(def => moduleVisible(def.module) && (!def.visible || def.visible(permissions)))
  const shown = widgets.flatMap(widget => {
    const def = available.find(entry => entry.type === widget.type)
    return def ? [{ widget, def }] : []
  })

  const change = (next: WidgetInstance[]) => { setWidgets(next); saveLayout(next) }
  const reset = () => {
    setWidgets(DEFAULT_WIDGETS)
    try { localStorage.removeItem(STORAGE_KEY) } catch { /* nichts gespeichert */ }
  }
  /** Tauscht mit der nächsten sichtbaren Kachel; ausgeblendete dazwischen bleiben an ihrem Platz. */
  const move = (from: string, to: string) => {
    const next = [...widgets], a = next.findIndex(w => w.id === from), b = next.findIndex(w => w.id === to)
    ;[next[a], next[b]] = [next[b], next[a]]
    change(next)
  }

  return (
    <div className="widget-grid-wrapper">
      {editing && (
        <div className="widget-grid-toolbar">
          <button type="button" className="btn btn--secondary btn--sm" onClick={() => setPickerOpen(true)}><Plus size={14} aria-hidden="true" /> Kachel hinzufügen</button>
          <button type="button" className="btn btn--secondary btn--sm" onClick={reset}><RotateCcw size={14} aria-hidden="true" /> Anordnung zurücksetzen</button>
          <span>Änderungen werden sofort gespeichert.</span>
        </div>
      )}

      <div className="widget-grid">
        {shown.map(({ widget, def }, index) => (
          <div key={widget.id} className={`widget-grid__cell ${def.type === 'kpi' ? 'widget-grid__cell--full' : def.defaultSize === '2x1' ? 'widget-grid__cell--wide' : ''}`}>
            <WidgetContainer
              title={def.title}
              icon={def.icon}
              bare={def.type === 'kpi'}
              editing={editing}
              collapsed={widget.collapsed}
              onToggleCollapse={() => change(widgets.map(w => w.id === widget.id ? { ...w, collapsed: !w.collapsed } : w))}
              onRemove={() => change(widgets.filter(w => w.id !== widget.id))}
              onMoveUp={index > 0 ? () => move(widget.id, shown[index - 1].widget.id) : undefined}
              onMoveDown={index < shown.length - 1 ? () => move(widget.id, shown[index + 1].widget.id) : undefined}
            >
              <def.component widgetId={widget.id} />
            </WidgetContainer>
          </div>
        ))}
      </div>

      {shown.length === 0 && (
        <div className="widget-grid-empty">
          <h3>Keine Kacheln aktiv</h3>
          <p>Fügen Sie nur die Ansichten hinzu, die im Lageralltag gebraucht werden.</p>
          <button type="button" className="btn btn--primary" onClick={() => setPickerOpen(true)}><Plus size={16} aria-hidden="true" /> Kachel hinzufügen</button>
        </div>
      )}

      <WidgetPicker
        isOpen={pickerOpen}
        onClose={() => setPickerOpen(false)}
        availableWidgets={available}
        activeWidgetTypes={widgets.map(w => w.type)}
        onAddWidget={type => change([...widgets, { id: `w-${type}-${Date.now()}`, type, collapsed: false }])}
      />
    </div>
  )
}
