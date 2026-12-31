// i18n: aus – liest Texte, die auf Belegen stehen
import type { DocumentItem } from '../../types/invoice'
import { rentalPeriods, withoutPeriod } from '../Invoices/documentLanguage'

/** „4 × Scheinwerfer, Miete 01.05. bis 03.05.“ wird zu Name und Stückzahl; Tage sind keine Stückzahl. */
export function readPosition(item: DocumentItem): { name: string; pieces: number } {
  const [line = ''] = item.description.split('\n')
  const [, count, rest = ''] = /^\s*(?:(\d{1,6})\s*[×x]\s+)?(.*)$/.exec(line) ?? []
  const byTime = /^(tag|stunde|woche|monat|pauschal)/i.test(item.unit)
  return { name: withoutPeriod(rest).replace(/, Miete\b.*$/, '').trim(), pieces: count ? Number(count) : byTime || !Number.isInteger(item.quantity) ? 1 : item.quantity }
}

/** Mietzeitraum aus „…, Miete 01.05.2026 bis 03.05.2026, 12:00 Uhr“: frühester Beginn und spätestes Ende aller Positionen. */
export function rentalPeriod(items: DocumentItem[]) {
  const periods = items.flatMap(item => rentalPeriods(item.description))
  // Ohne Uhrzeit beginnt ein Tag um Mitternacht und endet erst mit dem nächsten.
  const [first] = [...periods].sort((a, b) => `${a.start} ${a.startTime}`.localeCompare(`${b.start} ${b.startTime}`))
  const [last] = [...periods].sort((a, b) => `${b.end} ${b.endTime || '24:00'}`.localeCompare(`${a.end} ${a.endTime || '24:00'}`))
  return { start: first?.start ?? '', startTime: first?.startTime ?? '', end: last?.end ?? '', endTime: last?.endTime ?? '' }
}
