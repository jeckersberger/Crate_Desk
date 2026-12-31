// i18n: aus – diese Texte stehen auf Belegen
import type { TourType } from '../../types/transport'
import { berlinClock, isDay } from '../../utils/berlinTime'

/** Sprachen der Belege wie in services/invoice (documentLanguages); eine weitere braucht hier Texte und dort eine Datei in wording/. */
export const DOCUMENT_LANGUAGES = [{ value: 'de', label: 'Deutsch' }, { value: 'en', label: 'English' }]
export const documentLanguageName = (code: string) => DOCUMENT_LANGUAGES.find(entry => entry.value === code)?.label ?? code

/** Fahrt eines Belegs: Tag (leer ohne Termin) und einfache Strecke in Kilometern. */
export interface TripWording { type: TourType; date: string; roundTrip: boolean; km: number }

/** Mietzeitraum als deutsche Kalendertage; Uhrzeiten sind bei ganzen Tagen leer. */
export interface RentalPeriod { start: string; startTime: string; end: string; endTime: string }

interface Wording {
  device: string
  intro_text: string
  outro_text: string
  subject: (project: string) => string
  period: (period: RentalPeriod) => string
  /** Findet genau das, was `period` schreibt. */
  pattern: RegExp
  read: (match: RegExpExecArray) => RentalPeriod
  trip: (trip: TripWording) => string
  tripPattern: RegExp
  readTrip: (match: RegExpExecArray) => TripWording
}

const MONTHS = ['Jan', 'Feb', 'Mar', 'Apr', 'May', 'Jun', 'Jul', 'Aug', 'Sep', 'Oct', 'Nov', 'Dec']
const germanBound = (date: string, time: string) => `${date.split('-').reverse().join('.')}${time && `, ${time} Uhr`}`
const englishBound = (date: string, time: string) => { const [year, month, day] = date.split('-').map(Number); return `${day} ${MONTHS[month - 1]} ${year}${time && `, ${time}`}` }
const GERMAN = '(\\d{2})\\.(\\d{2})\\.(\\d{4})(?:, (\\d{2}:\\d{2}) Uhr)?'
const ENGLISH = `(\\d{1,2}) (${MONTHS.join('|')}) (\\d{4})(?:, (\\d{2}:\\d{2}))?`
const monthNumber = (month: string) => String(MONTHS.indexOf(month) + 1).padStart(2, '0')

const TRIPS: Record<'de' | 'en', Record<TourType, string>> = { de: { delivery: 'Anlieferung', pickup: 'Abholung', transfer: 'Umlagerung' }, en: { delivery: 'delivery', pickup: 'collection', transfer: 'transfer' } }
const tripType = (words: Record<TourType, string>, word: string) => (Object.keys(words) as TourType[]).find(type => words[type] === word) ?? 'delivery'
const kilometres = (km: number, locale: string) => km.toLocaleString(locale, { minimumFractionDigits: 1, maximumFractionDigits: 1, useGrouping: false })

const WORDINGS: Record<string, Wording> = {
  de: {
    device: 'Gerät', intro_text: 'Gerne unterbreiten wir Ihnen folgendes Angebot:', outro_text: 'Wir freuen uns auf Ihre Rückmeldung.', subject: project => `Angebot ${project}`,
    period: ({ start, startTime, end, endTime }) => `, Miete ${germanBound(start, startTime)} bis ${germanBound(end, endTime)}`,
    pattern: new RegExp(`, Miete ${GERMAN} bis ${GERMAN}`, 'g'),
    read: ([, day, month, year, time = '', lastDay, lastMonth, lastYear, lastTime = '']) => ({ start: `${year}-${month}-${day}`, startTime: time, end: `${lastYear}-${lastMonth}-${lastDay}`, endTime: lastTime }),
    trip: ({ type, date, roundTrip, km }) => `Transport: ${TRIPS.de[type]}${date && ` am ${germanBound(date, '')}`} (${roundTrip ? 'Hin- und Rückfahrt, 2 × ' : 'einfache Fahrt, '}${kilometres(km, 'de-DE')} km)`,
    tripPattern: new RegExp(`Transport: (${Object.values(TRIPS.de).join('|')})(?: am (\\d{2})\\.(\\d{2})\\.(\\d{4}))? \\((Hin- und Rückfahrt, 2 × |einfache Fahrt, )(\\d+),(\\d) km\\)`, 'g'),
    readTrip: ([, word, day, month, year, way, whole, tenth]) => ({ type: tripType(TRIPS.de, word), date: day ? `${year}-${month}-${day}` : '', roundTrip: way.startsWith('Hin'), km: Number(`${whole}.${tenth}`) }),
  },
  en: {
    device: 'Item', intro_text: 'We are pleased to offer you the following:', outro_text: 'We look forward to hearing from you.', subject: project => `Quote ${project}`,
    period: ({ start, startTime, end, endTime }) => `, rental ${englishBound(start, startTime)} to ${englishBound(end, endTime)}`,
    pattern: new RegExp(`, rental ${ENGLISH} to ${ENGLISH}`, 'g'),
    read: ([, day, month, year, time = '', lastDay, lastMonth, lastYear, lastTime = '']) => ({
      start: `${year}-${monthNumber(month)}-${day.padStart(2, '0')}`, startTime: time, end: `${lastYear}-${monthNumber(lastMonth)}-${lastDay.padStart(2, '0')}`, endTime: lastTime,
    }),
    trip: ({ type, date, roundTrip, km }) => `Transport: ${TRIPS.en[type]}${date && ` on ${englishBound(date, '')}`} (${roundTrip ? 'round trip, 2 × ' : 'one way, '}${kilometres(km, 'en-GB')} km)`,
    tripPattern: new RegExp(`Transport: (${Object.values(TRIPS.en).join('|')})(?: on (\\d{1,2}) (${MONTHS.join('|')}) (\\d{4}))? \\((round trip, 2 × |one way, )(\\d+)\\.(\\d) km\\)`, 'g'),
    readTrip: ([, word, day, month, year, way, whole, tenth]) => ({ type: tripType(TRIPS.en, word), date: day ? `${year}-${monthNumber(month)}-${day.padStart(2, '0')}` : '', roundTrip: way.startsWith('round'), km: Number(`${whole}.${tenth}`) }),
  },
}
const wording = (code: string) => WORDINGS[code] ?? WORDINGS.de

const clock = (bound: string) => isDay(bound) ? { date: bound, time: '' } : berlinClock(bound)

/** „Scheinwerfer, Miete 01.05.2026 bis 03.05.2026, 12:00 Uhr“ in der Sprache des Belegs. */
export function rentalText(code: string, name: string, start: string, end: string): string {
  const from = clock(start), until = clock(end), text = wording(code)
  return (name || text.device) + text.period({ start: from.date, startTime: from.time, end: until.date, endTime: until.time })
}

/** „Transport: Anlieferung am 01.10.2026 (Hin- und Rückfahrt, 2 × 45,3 km)“ in der Sprache des Belegs. */
export const tripText = (code: string, trip: TripWording) => wording(code).trip(trip)

/** Alle Mietzeiträume, die CrateDesk in einen Text geschrieben hat, gleich in welcher Sprache. */
export const rentalPeriods = (text: string): RentalPeriod[] => Object.values(WORDINGS).flatMap(entry => [...text.matchAll(entry.pattern)].map(entry.read))
/** Der Text vor dem Mietzeitraum. */
export const withoutPeriod = (text: string) => text.slice(0, Math.min(text.length, ...Object.values(WORDINGS).map(entry => text.search(new RegExp(entry.pattern.source))).filter(at => at >= 0)))
/** Schreibt Mietzeiträume und Fahrten in die Sprache des Belegs um; alles andere bleibt. */
export const translateLine = (text: string, code: string) => Object.values(WORDINGS).reduce((result, entry) => result
  .replace(entry.pattern, found => wording(code).period(entry.read(new RegExp(entry.pattern.source).exec(found)!)))
  .replace(entry.tripPattern, found => wording(code).trip(entry.readTrip(new RegExp(entry.tripPattern.source).exec(found)!))), text)

export const quoteTexts = (code: string, project = '') => {
  const { intro_text, outro_text, subject } = wording(code)
  return { subject: project && subject(project).slice(0, 200), intro_text, outro_text }
}
type QuoteTextKey = keyof ReturnType<typeof quoteTexts>

/** Tauscht unveränderte Vorschläge gegen die der neuen Sprache; Selbstgeschriebenes bleibt. */
export function translateQuoteTexts<T extends Record<QuoteTextKey, string>>(texts: T, from: string, to: string, project = ''): T {
  const before = quoteTexts(from, project), after = quoteTexts(to, project)
  const keys = Object.keys(before) as QuoteTextKey[]
  return { ...texts, ...Object.fromEntries(keys.filter(key => texts[key].trim() === before[key]).map(key => [key, after[key]])) }
}
