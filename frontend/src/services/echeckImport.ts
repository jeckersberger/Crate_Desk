import { wireReader, wireRequest } from './moduleWire'
import { RESULT_LABELS } from './maintenance'
import type { TestResult } from '../types/maintenance'

export interface ImportedTest {
  equipment_id: string
  check_date: string
  /** Ordnet mehrere Prüfungen desselben Tages. */
  check_time: string
  next_check_date?: string
  result: 'passed' | 'failed' | 'conditional'
  test_standard: string
  performed_by: string
  measuring_device: string
  visual_inspection_ok?: boolean
  functional_test_ok?: boolean
  protection_conductor_resistance?: number
  insulation_resistance?: number
  leakage_current?: number
  protection_conductor_limit?: number
  limit_reason?: string
  notes: string
}

const STATUS = { ready: '', saved: '', duplicate: '', rejected: '', open: '' }
export interface ImportOutcome { status: keyof typeof STATUS; result: TestResult | null; message: string; sameDay: boolean; later: boolean; hold: boolean }
export interface CodeMatch { code: string; id: string; name: string; detail: string }

const BATCH = 25
const CODES = 500

function parseOutcome(value: unknown): ImportOutcome {
  const r = wireReader(value, 'E-Check-Import')
  return {
    status: r.oneOf('status', STATUS), result: r.optional('result', key => r.oneOf(key, RESULT_LABELS)), message: r.optional('message', r.text) ?? '',
    sameDay: r.optional('same_day', r.flag) ?? false, later: r.optional('later', r.flag) ?? false, hold: r.optional('hold_active', r.flag) ?? false,
  }
}
function parseMatch(value: unknown): CodeMatch {
  const r = wireReader(value, 'Gerätesuche'), detail = (['barcode', 'serial_number', 'sku'] as const).map(key => r.optional(key, r.text) ?? '')
  return { code: r.text('code'), id: r.id('id'), name: r.text('name'), detail: [...new Set(detail)].filter(Boolean).join(' · ') }
}
const list = <T>(name: string, parse: (value: unknown) => T) => (value: unknown) => wireReader({ rows: value }, name).list('rows', parse)

export const echeckImport = {
  /** Alle Geräte zu den Nummern; mehrere Treffer je Nummer bleiben sichtbar. */
  async match(codes: string[]): Promise<CodeMatch[]> {
    const wanted = [...new Set(codes)], found: CodeMatch[] = []
    for (let at = 0; at < wanted.length; at += CODES)
      found.push(...await wireRequest('post', '/api/v1/equipment/match-codes', list('Gerätesuche', parseMatch), { codes: wanted.slice(at, at + CODES) }))
    return found
  },

  /**
   * Prüft oder übernimmt Prüfungen, die neueste zuerst: So sperrt eine alte, nicht
   * bestandene Prüfung kein Gerät, das inzwischen in Ordnung ist. report bekommt die
   * Ergebnisse nach und nach mit ihrer Stelle in tests.
   */
  async run(tests: ImportedTest[], dryRun: boolean, report: (done: Array<[number, ImportOutcome]>) => void, stopped: () => boolean = () => false): Promise<void> {
    let open = tests.map((_, index) => index).sort((a, b) => {
      const x = tests[a], y = tests[b]
      return y.check_date.localeCompare(x.check_date) || x.check_time.localeCompare(y.check_time) || a - b
    })
    while (open.length && !stopped()) {
      const part = open.slice(0, BATCH)
      const outcomes = await wireRequest('post', '/api/v1/maintenance/echeck/import', list('E-Check-Import', parseOutcome), { dry_run: dryRun, rows: part.map(index => tests[index]) })
      if (outcomes.length !== part.length) throw new Error('Der Server hat nicht alle Prüfungen bestätigt. Bitte erneut starten.')
      const done = part.map((index, at) => [index, outcomes[at]] as [number, ImportOutcome]).filter(([, outcome]) => outcome.status !== 'open')
      if (!done.length) throw new Error('Der Server hat keine Prüfung angenommen. Bitte erneut starten.')
      report(done)
      const finished = new Set(done.map(([index]) => index))
      open = open.filter(index => !finished.has(index))
    }
  },
}
