import { useState } from 'react'
import { Plus, Trash2 } from 'lucide-react'
import type { ConfigValue } from '../../../services/configValues'
import { formatPercent } from '../../../services/finance'
import { readCashTerms } from '../../Invoices/documentDraft'
import { asObject, asText } from '../configObject'
import { SaveFooter, SettingPage } from '../SettingPage'
import { useSetting } from '../useSetting'
import '../Settings.scss'

interface PaymentTerm { id: string; name: string; days: number; is_default: boolean; /** Skonto in Hundertstel Prozent und Frist; 0 heißt keines. */ cash_discount_pct: number; cash_discount_days: number }

const NO_DISCOUNT = { cash_discount_pct: 0, cash_discount_days: 0 }
const count = (value: ConfigValue | undefined) => typeof value === 'number' && value > 0 ? value : 0
const SUGGESTED: PaymentTerm[] = [
  { id: '1', name: 'Sofort fällig', days: 0, is_default: false, ...NO_DISCOUNT },
  { id: '2', name: '14 Tage netto', days: 14, is_default: true, ...NO_DISCOUNT },
  { id: '3', name: '30 Tage netto', days: 30, is_default: false, ...NO_DISCOUNT },
]

function readTerms(raw: ConfigValue): PaymentTerm[] {
  const { terms } = asObject(raw)
  if (!Array.isArray(terms)) return SUGGESTED
  return terms.map(asObject).flatMap((term, index) => typeof term.days === 'number'
    ? [{ id: asText(term.id) || String(index), name: asText(term.name), days: term.days, is_default: term.is_default === true, cash_discount_pct: count(term.cash_discount_pct), cash_discount_days: count(term.cash_discount_days) }] : [])
}

/** The top level repeats the default term; invoices and quotes read only those fields. */
const writeTerms = (terms: PaymentTerm[]): ConfigValue => {
  const standard = terms.find(term => term.is_default)
  return { terms: terms.map(term => ({ ...term })), days: standard?.days ?? 0, cash_discount_pct: standard?.cash_discount_pct ?? 0, cash_discount_days: standard?.cash_discount_days ?? 0 }
}

/** Skonto aus zwei Feldern; ein Text nennt den Fehler. */
function readDiscount(pct: string, days: string, term: number): typeof NO_DISCOUNT | string {
  try {
    const terms = readCashTerms(pct, days)
    return terms.cash_discount_days > term ? 'Die Skontofrist darf nicht länger sein als die Zahlungsfrist.' : terms
  } catch (error) { return error instanceof Error ? error.message : '' }
}

export default function PaymentTermsPage() {
  const { form: terms, change, save, loading, loadError, reload } = useSetting<PaymentTerm[]>('finance.payment_terms', readTerms, writeTerms)
  const [name, setName] = useState('')
  const [days, setDays] = useState('')
  const [cashPct, setCashPct] = useState('')
  const [cashDays, setCashDays] = useState('')
  const parsedDays = /^\d{1,3}$/.test(days) ? Number(days) : null
  const discount = parsedDays === null ? NO_DISCOUNT : readDiscount(cashPct, cashDays, parsedDays)
  const problem = terms && !terms.some(term => term.is_default) ? 'Bitte eine Zahlungsbedingung als Standard wählen.' : ''
  const add = () => {
    if (!terms || !name.trim() || parsedDays === null || typeof discount === 'string') return
    change([...terms, { id: crypto.randomUUID(), name: name.trim(), days: parsedDays, is_default: terms.length === 0, ...discount }])
    setName('')
    setDays('')
    setCashPct('')
    setCashDays('')
  }
  return (
    <SettingPage title="Zahlungsbedingungen" intro="Frist und Skonto der Standardbedingung werden in neuen Angeboten und Rechnungen vorgeschlagen." loading={loading} loadError={loadError} reload={reload}>
      {terms && <>
        <div className="sp-card">
          <h3 className="sp-card__title">Neue Zahlungsbedingung</h3>
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: 'var(--spacing-3)', alignItems: 'flex-end' }}>
            <div className="sp-field" style={{ flex: '1 1 180px' }}><label className="sp-label" htmlFor="term-name">Bezeichnung</label><input id="term-name" className="sp-input" value={name} maxLength={100} onChange={event => setName(event.target.value)} placeholder="z. B. 60 Tage netto" /></div>
            <div className="sp-field" style={{ width: 120 }}><label className="sp-label" htmlFor="term-days">Tage</label><input id="term-days" className="sp-input" type="number" min={0} max={999} value={days} onChange={event => setDays(event.target.value)} /></div>
            <div className="sp-field" style={{ width: 110 }}><label className="sp-label" htmlFor="term-cash-pct">Skonto %</label><input id="term-cash-pct" className="sp-input" inputMode="decimal" value={cashPct} placeholder="keines" onChange={event => setCashPct(event.target.value)} /></div>
            <div className="sp-field" style={{ width: 150 }}><label className="sp-label" htmlFor="term-cash-days">Skontofrist (Tage)</label><input id="term-cash-days" className="sp-input" inputMode="numeric" value={cashDays} onChange={event => setCashDays(event.target.value)} /></div>
            <button type="button" className="sp-btn sp-btn--primary" onClick={add} disabled={!name.trim() || parsedDays === null || typeof discount === 'string'} aria-label="Zahlungsbedingung hinzufügen"><Plus size={16} /></button>
          </div>
          {typeof discount === 'string' && <p className="module-hint" role="status">{discount}</p>}
        </div>
        <div className="sp-card" style={{ padding: 0, overflow: 'hidden' }}>
          <table className="sp-table">
            <thead><tr><th>Bezeichnung</th><th>Frist</th><th>Skonto</th><th>Standard</th><th aria-label="Aktionen"></th></tr></thead>
            <tbody>{terms.map(term => (
              <tr key={term.id}>
                <td>{term.name}</td>
                <td>{term.days === 0 ? 'Sofort' : term.days === 1 ? '1 Tag' : `${term.days} Tage`}</td>
                <td>{term.cash_discount_pct ? `${formatPercent(term.cash_discount_pct)} in ${term.cash_discount_days} Tagen` : '—'}</td>
                <td><input type="radio" name="default-term" aria-label={`${term.name} als Standard`} checked={term.is_default} onChange={() => change(terms.map(item => ({ ...item, is_default: item.id === term.id })))} /></td>
                <td><button type="button" className="sp-btn sp-btn--secondary" aria-label={`${term.name} entfernen`} onClick={() => change(terms.filter(item => item.id !== term.id))}><Trash2 size={14} /></button></td>
              </tr>
            ))}</tbody>
          </table>
        </div>
        <SaveFooter save={save} problem={problem} onSave={() => save.mutate(terms)} />
      </>}
    </SettingPage>
  )
}
