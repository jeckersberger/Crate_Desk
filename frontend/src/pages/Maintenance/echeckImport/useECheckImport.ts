import { useCallback, useEffect, useRef, useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { echeckImport, type CodeMatch, type ImportOutcome } from '../../../services/echeckImport'
import { wireError } from '../../../services/moduleWire'
import { refreshMaintenance } from '../useMaintenance'
import type { ImportSettings } from './columns'
import { parseRows, type ParsedRow } from './values'

export interface ImportDevice { id: string; name: string }
export interface ImportRow extends ParsedRow { device: ImportDevice | null; candidates: CodeMatch[]; outcome: ImportOutcome | null; allowed: boolean }
export type Group = 'ready' | 'check' | 'known' | 'saved'

export function groupOf(row: ImportRow): Group {
  if (row.outcome?.status === 'saved') return 'saved'
  if (row.outcome?.status === 'duplicate') return 'known'
  return row.outcome?.status === 'ready' && (!row.outcome.sameDay || row.allowed) ? 'ready' : 'check'
}

/** Eine zweite Nummer hilft, wenn die erste nichts oder mehreres trifft. */
function locate(row: ParsedRow, matches: Map<string, CodeMatch[]>): CodeMatch[] {
  const first = matches.get(row.code) ?? [], second = matches.get(row.serial) ?? []
  if (!first.length) return second
  const both = first.filter(item => second.some(other => other.id === item.id))
  return first.length > 1 && both.length ? both : first
}

/** Prüft die Zeilen einer Datei, ordnet Geräte zu und übernimmt die Prüfungen. */
export function useECheckImport() {
  const client = useQueryClient()
  const [rows, setRows] = useState<ImportRow[]>([])
  const [phase, setPhase] = useState<'idle' | 'checking' | 'ready' | 'importing' | 'done'>('idle')
  const [progress, setProgress] = useState({ done: 0, total: 0 })
  const [error, setError] = useState('')
  const turn = useRef(0)
  // Wer die Seite verlässt, hält die Übernahme nach dem laufenden Paket an.
  useEffect(() => () => { turn.current++ }, [])

  const run = useCallback(async (list: ImportRow[], dryRun: boolean, current: number) => {
    const open = list.filter(row => row.test && row.device && (dryRun ? !row.outcome : groupOf(row) === 'ready'))
    setProgress({ done: 0, total: open.length })
    await echeckImport.run(open.map(row => ({ ...row.test!, equipment_id: row.device!.id })), dryRun, done => {
      if (turn.current !== current) return
      const found = new Map(done.map(([index, outcome]) => [open[index].line, outcome]))
      setRows(all => all.map(row => found.has(row.line) ? { ...row, outcome: found.get(row.line)! } : row))
      setProgress(value => ({ ...value, done: value.done + done.length }))
    }, () => turn.current !== current)
  }, [])

  const attempt = useCallback(async (busy: 'checking' | 'importing', after: 'ready' | 'done', work: (current: number) => Promise<void>) => {
    const current = ++turn.current
    setError(''); setPhase(busy)
    try {
      await work(current)
      if (turn.current === current) setPhase(after)
    } catch (failure) {
      if (turn.current === current) { setError(wireError(failure)); setPhase('ready') }
    }
  }, [])

  const check = useCallback((table: string[][], settings: ImportSettings) => attempt('checking', 'ready', async current => {
    const parsed = parseRows(table, settings)
    setRows([])
    const matches = new Map<string, CodeMatch[]>()
    for (const match of await echeckImport.match(parsed.flatMap(row => [row.code, row.serial]).filter(Boolean))) matches.set(match.code, [...matches.get(match.code) ?? [], match])
    if (turn.current !== current) return
    const list = parsed.map((row): ImportRow => {
      const candidates = locate(row, matches)
      return { ...row, candidates, device: candidates.length === 1 ? candidates[0] : null, outcome: null, allowed: false }
    })
    setRows(list)
    await run(list, true, current)
  }), [attempt, run])

  /** Gilt für alle Zeilen mit derselben Nummer. */
  const choose = (chosen: ImportRow, device: ImportDevice) => attempt('checking', 'ready', async current => {
    const list = rows.map(row => row.code === chosen.code && row.serial === chosen.serial && row.outcome?.status !== 'saved' ? { ...row, device, outcome: null } : row)
    setRows(list)
    await run(list, true, current)
  })
  const recheck = () => attempt('checking', 'ready', current => run(rows, true, current))
  const allow = (line: number, allowed: boolean) => setRows(all => all.map(row => row.line === line ? { ...row, allowed } : row))
  const save = () => attempt('importing', 'done', async current => { try { await run(rows, false, current) } finally { void refreshMaintenance(client) } })
  const reset = () => { turn.current++; setRows([]); setPhase('idle'); setError('') }
  return { rows, phase, progress, error, check, choose, recheck, allow, save, reset }
}
