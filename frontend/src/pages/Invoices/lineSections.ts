import { formatMoney, formatQuantity } from '../../services/finance'
import type { LineSection, LineUsage } from '../../types/invoice'

// Gliederung der Positionen auf Belegen, in der Ansicht und im Kundenlink wie im PDF.

const HEADINGS: Record<LineSection, string> = { rental: 'Mietgeräte', consumable: 'Verbrauchsmaterial', staff: 'Personal', transport: 'Transport', other: 'Weitere Leistungen' }
const ONE: Record<string, string> = { Tage: 'Tag', Stunden: 'Stunde', Wochen: 'Woche', Monate: 'Monat' }

export const heading = (line: LineUsage) => line.section === 'rental' && line.category ? line.category : HEADINGS[line.section]

/** Überschrift je Position, wo eine neue beginnt; ohne Unterschied braucht es keine. */
export function headings(lines: LineUsage[]): string[] {
  const titles = lines.map(heading)
  if (titles.every(title => title === titles[0]) && !lines[0]?.category) return titles.map(() => '')
  return titles.map((title, index) => title === titles[index - 1] ? '' : title)
}

/** „je Tag“, „je Stunde“ … */
export const perUnit = (unit: string) => `je ${ONE[unit] ?? unit}`

export function durationText(line: LineUsage): string {
  if (!line.duration) return ''
  const text = `${formatQuantity(line.duration)} ${line.duration === 1 ? ONE[line.duration_unit] ?? line.duration_unit : line.duration_unit}`
  return line.duration_rate ? `${text} × ${formatMoney(line.duration_rate)}` : text
}
