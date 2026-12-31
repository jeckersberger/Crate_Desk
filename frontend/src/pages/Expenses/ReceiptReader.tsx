import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { expenseApi } from '../../services/expense'
import { formatMoney, formatPercent } from '../../services/finance'
import { wireError } from '../../services/moduleWire'
import type { ReceiptReading } from '../../types/expense'
import './ReceiptReader.scss'

/** Liest eine gewählte Datei aus. Wer nicht warten will, bricht mit skip ab und trägt selbst ein. */
export function useReceiptReading(file: File | null, onRead: (reading: ReceiptReading) => void) {
  const [state, setState] = useState<{ file: File; reading?: ReceiptReading; problem?: string } | null>(null)
  const request = useRef<AbortController | null>(null), done = useRef(onRead)
  useEffect(() => { done.current = onRead })
  useEffect(() => {
    if (!file) return
    const stop = new AbortController()
    request.current = stop
    expenseApi.readReceipt(file, stop.signal).then(
      reading => { if (!stop.signal.aborted) { setState({ file, reading }); done.current(reading) } },
      error => { if (!stop.signal.aborted) setState({ file, problem: wireError(error) }) },
    )
    return () => stop.abort()
  }, [file])
  const current = state?.file === file ? state : null
  return { busy: !!file && !current, reading: current?.reading, problem: current?.problem, skip: () => { request.current?.abort(); if (file) setState({ file }) } }
}

/** Kennzeichnet ein unsicher gelesenes Feld, bis jemand es ändert oder bestätigt. */
export function Doubtful({ open, label, found, required, onConfirm, children }: { open: boolean; label: string; found: boolean; required: boolean; onConfirm: () => void; children: ReactNode }) {
  return (
    <div className={open ? 'doubtful' : undefined}>
      {children}
      {open && <p className="doubtful__note"><strong>{found ? 'Bitte prüfen' : 'Nicht gefunden'}</strong>{(found || !required) && <button type="button" className="btn btn--secondary btn--sm" aria-label={`${label} bestätigen`} onClick={onConfirm}>{found ? 'Stimmt' : 'Steht nicht drauf'}</button>}</p>}
    </div>
  )
}

const HINTS: Record<string, string> = {
  foreign_currency: 'Der Beleg ist nicht in Euro. Bitte den Betrag eintragen, der vom Konto abging.',
  credit_note: 'Das sieht nach einer Gutschrift aus. Als Ausgabe gespeichert würde der Betrag Ihre Kosten erhöhen statt senken.',
  reverse_charge: 'Laut Beleg schulden Sie die Umsatzsteuer selbst (Reverse Charge). Bitte klären Sie die Buchung mit Ihrer Steuerberatung.',
}

interface NotesProps { reading: ReceiptReading; open: number; adopting: boolean; onAdopt: () => void; onRate: (line: ReceiptReading['vat_lines'][number]) => void }

/** Sagt nach dem Auslesen, was noch zu tun ist. */
export function ReadingNotes({ reading, open, adopting, onAdopt, onRate }: NotesProps) {
  return (
    <div className="reading-notes" role="status">
      <p><strong>{open > 0 ? 'Beleg gelesen. Die gelb markierten Angaben sind unsicher.' : 'Beleg gelesen.'}</strong> Bitte vergleichen Sie alles kurz mit dem Beleg, bevor Sie speichern.</p>
      {reading.duplicate_id && <p>Dieser Beleg ist vermutlich schon erfasst. <Link to={`/expenses?id=${reading.duplicate_id}`} target="_blank">Vorhandene Ausgabe ansehen</Link></p>}
      {reading.e_invoice && <p>Die Datei ist eine E-Rechnung. Daraus lassen sich alle Angaben fehlerfrei übernehmen. <button type="button" className="btn btn--secondary btn--sm" disabled={adopting} onClick={onAdopt}>Als E-Rechnung öffnen</button></p>}
      {reading.hints.includes('mixed_vat') && <div>
        <p>Der Beleg enthält mehrere Steuersätze. Bitte je Satz eine eigene Ausgabe speichern und dafür denselben Beleg erneut einlesen.</p>
        <div className="reading-notes__rates">{reading.vat_lines.map(line => <button key={line.rate} type="button" className="btn btn--secondary btn--sm" onClick={() => onRate(line)}>{`${formatPercent(line.rate)}: ${formatMoney(line.gross)}`}</button>)}</div>
      </div>}
      {reading.hints.filter(hint => hint in HINTS).map(hint => <p key={hint}>{HINTS[hint]}</p>)}
    </div>
  )
}

/** Zeigt den gewählten Beleg neben dem Formular. */
export function ReceiptPreview({ file }: { file: File }) {
  const [url, setUrl] = useState('')
  useEffect(() => {
    const address = URL.createObjectURL(file)
    setUrl(address)
    return () => URL.revokeObjectURL(address)
  }, [file])
  if (!url) return null
  return file.type === 'application/pdf' ? <iframe className="receipt-preview" src={url} title="Vorschau des Belegs" /> : <img className="receipt-preview" src={url} alt="Vorschau des Belegs" />
}
