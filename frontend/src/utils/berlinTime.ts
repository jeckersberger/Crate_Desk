// Zeiten gelten in deutscher Zeit, egal wo der Rechner steht. Ein ganzer Tag
// läuft von Mitternacht bis Mitternacht, das Ende zählt nie mit. Tage mit
// Zeitumstellung haben deshalb 23 oder 25 Stunden.

const wall = new Intl.DateTimeFormat('de-DE', {
  timeZone: 'Europe/Berlin', hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit',
})
const hour = 3_600_000

export const isDay = (value: string) => /^\d{4}-\d{2}-\d{2}$/.test(value)
const nextDay = (date: string, days: number) => new Date(Date.parse(`${date}T00:00:00Z`) + days * 24 * hour).toISOString().slice(0, 10)
export const germanDate = (date: string) => date.split('-').reverse().join('.')

/** Datum und Uhrzeit, wie sie in Deutschland auf der Uhr stehen. */
export function berlinClock(instant: string | number): { date: string; time: string } {
  const parts = Object.fromEntries(wall.formatToParts(typeof instant === 'number' ? instant : Date.parse(instant)).map(part => [part.type, part.value]))
  return { date: `${parts.year.padStart(4, '0')}-${parts.month}-${parts.day}`, time: `${parts.hour}:${parts.minute}` }
}

/** Zeitpunkt zu deutscher Uhrzeit. Gibt es die Uhrzeit im Herbst doppelt, zählt die frühere, mit later die spätere. */
export function berlinInstant(date: string, time = '00:00', later = false): string {
  const asUtc = Date.parse(`${date}T${time}:00Z`)
  if (!isDay(date) || !/^\d{2}:\d{2}$/.test(time) || !Number.isFinite(asUtc)) throw new Error('Bitte Datum und Uhrzeit vollständig angeben.')
  const found = [asUtc - 2 * hour, asUtc - hour].filter(at => { const clock = berlinClock(at); return clock.date === date && clock.time === time })
  if (!found.length) throw new Error(`Die Uhrzeit ${time} gibt es am ${germanDate(date)} nicht: Die Uhr wird vorgestellt.`)
  return new Date(found[later ? found.length - 1 : 0]).toISOString().replace('.000Z', 'Z')
}

const midnight = (instant: string) => berlinClock(instant).time === '00:00'

/** Grenze eines Zeitraums als Zeitpunkt; ein Datum steht für den ganzen Tag. */
export const startInstant = (bound: string) => isDay(bound) ? berlinInstant(bound) : bound
export const endInstant = (bound: string) => isDay(bound) ? berlinInstant(nextDay(bound, 1)) : bound

/** Zeitpunkt als Grenze: Mitternacht wird zum ganzen Tag, alles andere bleibt genau. */
export const startBound = (instant: string) => midnight(instant) ? berlinClock(instant).date : instant
export const endBound = (instant: string) => midnight(instant) ? nextDay(berlinClock(instant).date, -1) : instant

/** Kalendertag einer Grenze. */
export const startDay = (bound: string) => isDay(bound) ? bound : berlinClock(bound).date
export const endDay = (bound: string) => isDay(bound) ? bound : berlinClock(Date.parse(bound) - 1).date

/** „24.06.2026, 12:30 Uhr“ */
export function momentText(instant: string): string {
  const { date, time } = berlinClock(instant)
  return `${germanDate(date)}, ${time} Uhr`
}
/** Datum oder „Datum, Uhrzeit“. */
export const boundText = (bound: string) => !bound ? '—' : isDay(bound) ? germanDate(bound) : momentText(bound)

/** Zeitraum aus Grenzen, Uhrzeiten nur, wo es welche gibt. */
export function periodText(start: string, end: string, between = ' – '): string {
  return start === end && isDay(start) ? boundText(start) : boundText(start) + between + boundText(end)
}
/** Beginn oder Ende aus einem Zeitpunkt, ganze Tage ohne Uhrzeit. */
export const startText = (instant: string) => boundText(startBound(instant))
export const endText = (instant: string) => boundText(endBound(instant))
/** Zeitraum aus Zeitpunkten, etwa einer Belegung. */
export const spanText = (from: string, until: string, between?: string) => periodText(startBound(from), endBound(until), between)

export interface ProjectPeriod { start_date?: string | null; end_date?: string | null; start_at?: string | null; end_at?: string | null }
/** Mietbeginn und Mietende eines Projekts: Uhrzeit, wo eine eingetragen ist, sonst der Tag. */
export const periodBounds = (item: ProjectPeriod) => ({ start: item.start_at || item.start_date?.slice(0, 10) || '', end: item.end_at || item.end_date?.slice(0, 10) || '' })
export const projectPeriodText = (item: ProjectPeriod, between?: string) => { const { start, end } = periodBounds(item); return periodText(start, end, between) }

/** Uhrzeit eines Eingabefelds, leer bei ganzen Tagen. */
export const clockTime = (instant?: string | null) => instant ? berlinClock(instant).time : ''

/** Dieselbe Uhrzeit als lokales Datum, damit Zeitachsen überall deutsche Zeit zeigen. */
export function wallDate(instant: string): Date {
  const { date, time } = berlinClock(instant)
  const [year, month, day] = date.split('-').map(Number), [hours, minutes] = time.split(':').map(Number)
  return new Date(year, month - 1, day, hours, minutes)
}
