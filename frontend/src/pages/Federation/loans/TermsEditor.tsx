import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Input } from '../../../components/Form/Input'
import { TextArea } from '../../../components/Form/TextArea'
import { moneyInput, parseMoney } from '../../../services/finance'
import { isStaff, loanService, refKey, sameItem, type ActionInput } from '../../../services/loans'
import { wireError } from '../../../services/moduleWire'
import type { Loan, LoanTerms } from '../../../types/loan'
import { LoanLines } from './LoanLines'
import { quantityText } from './loanText'
import { loanWords } from './loanWords'
import { periodInput, readPeriod } from './period'
import { PeriodFields } from './PeriodFields'

interface TermsEditorProps {
  loan: Loan
  /** Ausgangspunkt: der offene Wunsch oder der vereinbarte Stand. */
  base: LoanTerms
  busy: boolean
  onSend: (input: ActionInput) => void
  onCancel: () => void
}

/** Zeitraum und Mengen ändern. Der Verleiher nennt dabei Preise, der Leihende fragt sie beim Partner ab; bei Personal gibt es keine Preisliste, da nennt sie auch der Leihende. */
export function TermsEditor({ loan, base, busy, onSend, onCancel }: TermsEditorProps) {
  const lends = loan.role === 'lender', staff = isStaff(base), words = loanWords(staff), prices = lends || staff
  const [period, setPeriod] = useState(() => periodInput(base.from, base.until))
  const [lines, setLines] = useState(() => base.lines.map(line => ({ line, quantity: String(line.quantity), price: line.price === null ? '' : moneyInput(line.price) })))
  const [place, setPlace] = useState(base.place ?? '')
  const [note, setNote] = useState(''), [problem, setProblem] = useState(''), [priced, setPriced] = useState<LoanTerms | null>(null)
  const edit = (index: number, change: Partial<(typeof lines)[number]>) => { setPriced(null); setLines(lines.map((entry, at) => at === index ? { ...entry, ...change } : entry)) }

  const read = (): LoanTerms => {
    const wanted = lines.flatMap(({ line, quantity, price }) => {
      const count = /^\d{1,4}$/.test(quantity.trim()) ? Number(quantity) : -1
      if (count < 0 || count > (staff ? 100 : 1000)) throw new Error(staff ? `Bitte für „${line.name}“ eine ganze Anzahl bis 100 angeben.` : `Bitte für „${line.name}“ eine ganze Menge angeben. 0 nimmt das Gerät heraus.`)
      if (lends && count > line.quantity) throw new Error(`„${line.name}“ wurde nur ${line.quantity}-mal angefragt. Mehr lässt sich nicht vorschlagen.`)
      const cents = prices ? parseMoney(price) : line.price
      if (!lends && staff && price.trim() && (cents === null || cents < 0)) throw new Error(`Der Preis für „${line.name}“ ist ungültig.`)
      if (count > 0 && lends && (cents === null || cents < 0)) throw new Error(`Bitte für „${line.name}“ einen Preis angeben. 0 Euro ist möglich.`)
      return count > 0 ? [{ ...line, quantity: count, price: cents, seen: null }] : []
    })
    if (!wanted.length) throw new Error(words.nothingLeft)
    return { ...readPeriod(period), lines: wanted, place: (lends ? base.place ?? '' : place).trim() }
  }
  const quote = useMutation({ mutationFn: (terms: LoanTerms) => loanService.quote(loan.id, terms), onSuccess: setPriced })
  const next = () => {
    setProblem(''); quote.reset()
    try { const terms = read(); if (prices) onSend({ terms, note }); else quote.mutate(terms) } catch (error) { setProblem(wireError(error)) }
  }
  const unpriced = () => { try { const terms = read(); onSend({ note, terms: { ...terms, lines: terms.lines.map(line => ({ ...line, price: null })) } }) } catch (error) { setProblem(wireError(error)) } }

  return (
    <fieldset className="module-group" disabled={busy || quote.isPending}>
      <legend>{lends ? 'Änderung vorschlagen' : 'Änderung anfragen'}</legend>
      <div className="module-grid"><PeriodFields id="loan-change" value={period} onChange={value => { setPriced(null); setPeriod(value) }} />
        {staff && !lends && <Input label="Einsatzort" maxLength={300} value={place} onChange={event => setPlace(event.target.value)} />}</div>
      {lines.map(({ line, quantity, price }, index) => (
        <div key={refKey(line)} className="loan-edit" role="group" aria-label={line.name}>
          <strong>{line.name}<small>{lends ? `angefragt: ${quantityText(line)}` : staff ? '' : line.unit}</small></strong>
          <Input label={staff ? 'Anzahl' : 'Menge'} inputMode="numeric" value={quantity} onChange={event => edit(index, { quantity: event.target.value })} />
          {prices && <Input label={words.unitPriceInput} inputMode="decimal" value={price} placeholder="z. B. 45,00" onChange={event => edit(index, { price: event.target.value })} />}
        </div>
      ))}
      <p className="module-hint">{lends ? words.pricePer : words.zero}</p>
      <TextArea label={lends ? 'Nachricht an den Partner' : words.toLender} rows={2} maxLength={2000} value={note} onChange={event => setNote(event.target.value)} />
      {problem && <p className="module-alert" role="alert">{problem}</p>}
      {quote.error && <div className="module-alert" role="alert"><p>Der neue Preis ließ sich nicht abfragen. {wireError(quote.error)}</p>
        <button type="button" className="btn btn--secondary btn--sm" onClick={unpriced}>Ohne Preis anfragen</button></div>}
      {priced && <LoanLines title="So wird angefragt" terms={{ ...priced, lines: priced.lines.map(line => ({ ...line, name: base.lines.find(sameItem(line))?.name ?? line.name })) }} before={loan.terms} />}
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" onClick={onCancel}>Abbrechen</button>
        {priced ? <button type="button" className="btn btn--primary" onClick={() => onSend({ terms: priced, note })}>Änderung anfragen</button>
          : <button type="button" className="btn btn--primary" onClick={next}>{lends ? 'Vorschlag senden' : staff ? 'Änderung anfragen' : quote.isPending ? 'Preis wird abgefragt…' : 'Preis prüfen'}</button>}
      </div>
    </fieldset>
  )
}
