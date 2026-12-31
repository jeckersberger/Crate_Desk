import { berlinClock, berlinInstant, endInstant, periodBounds, startInstant, type ProjectPeriod } from '../../../utils/berlinTime'

/** Eingaben eines Zeitraums; ohne Uhrzeit zählt der ganze Tag. */
export interface PeriodInput { from: string; fromTime: string; until: string; untilTime: string }

const inputOf = (instant: string) => { const { date, time } = berlinClock(instant); return { date, time: time === '00:00' ? '' : time } }

export function periodInput(from: string, until: string): PeriodInput {
  const start = inputOf(from), end = inputOf(until)
  // Mitternacht am Ende heißt: der Vortag zählt noch ganz.
  const last = end.time ? end.date : berlinClock(Date.parse(until) - 1).date
  return { from: start.date, fromTime: start.time, until: last, untilTime: end.time }
}

export function projectPeriodInput(project?: ProjectPeriod | null): PeriodInput {
  const { start, end } = project ? periodBounds(project) : { start: '', end: '' }
  try { return start && end ? periodInput(startInstant(start), endInstant(end)) : { from: '', fromTime: '', until: '', untilTime: '' } }
  catch { return { from: '', fromTime: '', until: '', untilTime: '' } }
}

/** Wandelt die Eingaben in Zeitpunkte um und wirft einen Hinweis, wenn etwas fehlt. */
export function readPeriod(input: PeriodInput): { from: string; until: string } {
  if (!input.from || !input.until) throw new Error('Bitte den Zeitraum mit Beginn und Ende angeben.')
  const from = input.fromTime ? berlinInstant(input.from, input.fromTime) : startInstant(input.from)
  const until = input.untilTime ? berlinInstant(input.until, input.untilTime, true) : endInstant(input.until)
  if (Date.parse(until) <= Date.parse(from)) throw new Error('Das Ende muss nach dem Beginn liegen.')
  return { from, until }
}
