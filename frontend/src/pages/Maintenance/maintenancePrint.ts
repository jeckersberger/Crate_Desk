import { RESULT_LABELS, STANDARD_LABELS, TASK_STATUS_LABELS, TASK_TYPE_LABELS } from '../../services/maintenance'
import { formatDateTime } from '../../services/moduleWire'
import type { ElectricalTest, MaintenanceTask } from '../../types/maintenance'
import { toast } from '../../utils/toasts'
import { formatCents, formatDay, formatNumber } from './maintenanceViews'

const STYLE = `
  body { font: 14px/1.5 sans-serif; margin: 24px; color: #000; background: #fff; }
  h1 { font-size: 20px; margin: 0 0 16px; }
  dl { display: grid; grid-template-columns: max-content 1fr; gap: 4px 24px; margin: 0; }
  dt { font-weight: bold; } dd { margin: 0; white-space: pre-wrap; overflow-wrap: anywhere; }
  .label { width: 62mm; margin: 4mm; padding: 3mm; border: 1px solid #000; font-size: 11px; }
  .label h1 { font-size: 14px; margin-bottom: 2mm; } .label dl { gap: 1px 8px; }`

type Row = [string, string]

/** Öffnet eine Druckansicht. Alle Werte werden als Text gesetzt, nie als HTML. */
function printRows(title: string, rows: Row[], className = '') {
  const target = window.open('', '_blank')
  if (!target) { toast.error('Druckansicht blockiert', 'Bitte Pop-ups für diese Seite erlauben.'); return }
  const page = target.document
  const make = (tag: string, text = '') => { const element = page.createElement(tag); element.textContent = text; return element }
  const list = make('dl')
  rows.filter(([, value]) => value).forEach(([label, value]) => list.append(make('dt', label), make('dd', value)))
  const box = make('main')
  box.className = className
  box.append(make('h1', title), list)
  page.title = title
  page.documentElement.lang = 'de'
  page.head.append(make('style', STYLE))
  page.body.append(box)
  target.focus()
  target.print()
}

const answer = (ok: boolean | null) => ok === null ? 'Nicht erfasst' : ok ? 'In Ordnung' : 'Nicht in Ordnung'
const measure = (value: number | null, unit: string) => value === null ? 'Nicht gemessen' : `${formatNumber(value)} ${unit}`

export function printTestSticker(test: ElectricalTest, equipment: string) {
  printRows('Elektrische Prüfung', [
    ['Gerät', equipment], ['Ergebnis', RESULT_LABELS[test.result]], ['Geprüft', formatDay(test.check_date)],
    ['Nächste Prüfung', test.next_check_date ? formatDay(test.next_check_date) : 'Nicht festgelegt'], ['Prüfer', test.performed_by],
  ], 'label')
}

export function printTestReport(test: ElectricalTest, equipment: string) {
  printRows('Prüfprotokoll elektrische Prüfung', [
    ['Gerät', equipment], ['Geräte-ID', test.equipment_id], ['Prüfdatum', formatDay(test.check_date)],
    ['Nächster Prüftermin', test.next_check_date ? formatDay(test.next_check_date) : 'Nicht festgelegt'],
    ['Prüfnorm', test.test_standard ? STANDARD_LABELS[test.test_standard] : 'Nicht erfasst'], ['Prüfer', test.performed_by], ['Messgerät', test.measuring_device],
    ['Sichtprüfung', answer(test.visual_inspection_ok)], ['Funktionsprüfung', answer(test.functional_test_ok)],
    ['Schutzleiterwiderstand', measure(test.protection_conductor_resistance, 'Ohm')],
    ['Abweichender Grenzwert', test.protection_conductor_limit === null ? '' : `${formatNumber(test.protection_conductor_limit)} Ohm, Begründung: ${test.limit_reason}`],
    ['Isolationswiderstand', measure(test.insulation_resistance, 'MOhm')], ['Ableitstrom', measure(test.leakage_current, 'mA')],
    ['Ergebnis', RESULT_LABELS[test.result]], ['Bemerkungen', test.notes], ['Protokoll-ID', test.id],
  ])
}

export function printTaskReport(task: MaintenanceTask, equipment: string, assignee: string) {
  printRows(`${TASK_TYPE_LABELS[task.task_type]}: ${task.title}`, [
    ['Gerät', equipment], ['Status', TASK_STATUS_LABELS[task.status]], ['Zugewiesen an', assignee], ['Fällig am', formatDay(task.due_date)],
    ['Begonnen', task.started_at ? formatDateTime(task.started_at) : ''], ['Abgeschlossen', task.completed_at ? formatDateTime(task.completed_at) : ''],
    ['Beschreibung', task.description], ['Checkliste', task.checklist.map(item => `${item.done ? '[x]' : '[ ]'} ${item.text}`).join('\n')],
    ['Kosten', task.status === 'completed' ? formatCents(task.cost) : ''], ['Abschlussnotiz', task.completion_notes], ['Aufgaben-ID', task.id],
  ])
}
