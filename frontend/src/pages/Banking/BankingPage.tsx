import { useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useSearchParams } from 'react-router-dom'
import EmptyState from '../../components/EmptyState/EmptyState'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { Modal } from '../../components/Modal/Modal'
import { useDebounced } from '../../hooks/useDebounced'
import { counted, formatMoney } from '../../services/finance'
import { bankingApi, cashDiscount, invoicesApi, openAmount } from '../../services/invoices'
import { wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { INVOICE_STATUS_LABELS, MATCH_LABELS, type BankImport, type BankTransaction } from '../../types/invoice'
import { toast } from '../../utils/toasts'
import { Card, FinancePage, Loaded, showDay } from '../Invoices/financeViews'
import { useFinanceAction } from '../Invoices/useFinanceAction'

const MAX_BYTES = 10 * 1024 * 1024

function ConfirmMatch({ transaction, onClose }: { transaction: BankTransaction; onClose: () => void }) {
  const [term, setTerm] = useState(''), [invoiceId, setInvoiceId] = useState(transaction.matched_invoice_id ?? '')
  const search = useDebounced(term.trim())
  const invoices = useQuery({ queryKey: ['finance', 'open-invoices', search], queryFn: () => invoicesApi.list({ status: 'open', q: search || undefined }, 1, 100) })
  const rows = (invoices.data?.items ?? []).filter(invoice => openAmount(invoice) > 0), listed = rows.find(row => row.id === invoiceId)
  const single = useQuery({ queryKey: ['finance', 'invoice', invoiceId], queryFn: () => invoicesApi.get(invoiceId), enabled: !!invoiceId && !listed && !invoices.isPending })
  const [accepted, setAccepted] = useState(false)
  const chosen = listed ?? single.data, offer = chosen && chosen.id === invoiceId ? cashDiscount(chosen) : null
  const deducted = offer !== null && chosen !== undefined && transaction.amount === openAmount(chosen) - offer.amount, late = deducted && transaction.booking_date > offer.until
  const save = useFinanceAction({
    run: () => bankingApi.confirm(transaction.id, invoiceId, late && accepted),
    done: result => result.discount > 0 ? `${formatMoney(result.payment_amount)} und ${formatMoney(result.discount)} Skonto verbucht, Rechnung: ${INVOICE_STATUS_LABELS[result.invoice_status]}` : `${formatMoney(result.payment_amount)} verbucht, Rechnung: ${INVOICE_STATUS_LABELS[result.invoice_status]}`, failed: 'Zahlung konnte nicht verbucht werden',
    after: result => {
      if (result.excess > 0) toast.warning('Überzahlung', `${formatMoney(result.excess)} liegen über dem offenen Betrag und wurden nicht verbucht.`)
      onClose()
    },
  })
  const options = rows.map(invoice => ({ value: invoice.id, label: `${invoice.invoice_number}, ${invoice.customer_name}, offen ${formatMoney(openAmount(invoice))}` }))
  if (transaction.matched_invoice_id && !rows.some(row => row.id === transaction.matched_invoice_id)) options.unshift({ value: transaction.matched_invoice_id, label: `${transaction.matched_invoice_number}, ${transaction.matched_customer_name}` })
  return (
    <Modal isOpen onClose={save.isPending ? () => undefined : onClose} title="Zahlung verbuchen">
      <div className="module-ui">
        <p>{formatMoney(transaction.amount)} von {transaction.counterparty_name || 'unbekannt'} am {showDay(transaction.booking_date)}</p>
        {transaction.reference && <p className="module-hint">{transaction.reference}</p>}
        <Input id="match-search" type="search" label="Offene Rechnung suchen" maxLength={200} value={term} onChange={event => setTerm(event.target.value)}
          helperText={invoices.data && invoices.data.total > invoices.data.items.length ? 'Es gibt weitere Treffer. Bitte die Suche verfeinern.' : undefined} />
        <Select id="match-invoice" label="Rechnung" placeholder="Bitte wählen" value={invoiceId} options={options} error={invoices.error ? wireError(invoices.error) : undefined} onChange={event => { setInvoiceId(event.target.value); setAccepted(false) }} />
        {deducted && !late && <p className="module-hint">{`Der Kunde hat ${formatMoney(offer.amount)} Skonto abgezogen, vereinbart bis ${showDay(offer.until)}. Die Rechnung ist damit bezahlt.`}</p>}
        {late && <label className="finance-check"><input type="checkbox" checked={accepted} onChange={event => setAccepted(event.target.checked)} />{`${formatMoney(offer.amount)} Skonto trotzdem anerkennen (Frist war ${showDay(offer.until)})`}</label>}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={onClose}>Abbrechen</button>
          <button type="button" className="btn btn--primary" disabled={!invoiceId || save.isPending} onClick={() => save.mutate()}>Zahlung verbuchen</button>
        </div>
      </div>
    </Modal>
  )
}

function TransactionTable({ rows, manage, onConfirm }: { rows: BankTransaction[]; manage: boolean; onConfirm: (row: BankTransaction) => void }) {
  return (
    <div className="module-table-wrap">
      <table className="module-table">
        <thead><tr><th>Zahler oder Empfänger</th><th>Buchung</th><th>Verwendungszweck</th><th className="is-number">Betrag</th><th>Rechnung</th>{manage && <th>Aktion</th>}</tr></thead>
        <tbody>
          {rows.map(row => (
            <tr key={row.id}>
              <td>{row.counterparty_name || 'Ohne Namen'}{row.counterparty_iban && <small>{row.counterparty_iban}</small>}</td>
              <td>{showDay(row.booking_date)}</td>
              <td className="module-text">{row.reference || '—'}</td>
              <td className={`is-number ${row.amount < 0 ? 'is-warning' : ''}`}>{formatMoney(row.amount)}</td>
              <td>{row.matched_invoice_id ? <><Link to={`/invoices/${row.matched_invoice_id}`}>{row.matched_invoice_number || 'Rechnung öffnen'}</Link><small>{MATCH_LABELS[row.match_confidence]}</small></> : '—'}</td>
              {manage && <td>{row.amount > 0 && row.match_confidence !== 'confirmed' && <button type="button" className="btn btn--secondary btn--sm" onClick={() => onConfirm(row)}>Verbuchen</button>}</td>}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function BankingPage() {
  const { manage } = usePermissions()
  const [params, setParams] = useSearchParams()
  const booked = params.get('view') === 'booked'
  const picker = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<File | null>(null), [result, setResult] = useState<BankImport | null>(null), [confirming, setConfirming] = useState<BankTransaction | null>(null), [term, setTerm] = useState('')
  const transactions = useQuery({ queryKey: ['finance', 'transactions', booked], queryFn: () => bankingApi.transactions(booked) })
  const load = useFinanceAction({ run: bankingApi.import, done: data => `${counted(data.imported, 'Kontobewegung', 'Kontobewegungen')} eingelesen`, failed: 'Kontoauszug konnte nicht eingelesen werden', after: setResult })
  const match = useFinanceAction({ run: bankingApi.autoMatch, done: count => count === 0 ? 'Keine neuen Zuordnungen gefunden' : `${counted(count, 'Vorschlag', 'Vorschläge')} gefunden, bitte prüfen und verbuchen`, failed: 'Abgleich fehlgeschlagen' })
  const choose = (file?: File) => {
    if (!file) return
    setResult(null)
    setFile(file)
    if (file.size > MAX_BYTES) return void toast.error('Datei ist zu groß', 'Erlaubt sind höchstens 10 MB.')
    load.mutate({ file, force: false })
  }
  const needle = term.trim().toLowerCase()
  const visible = (rows: BankTransaction[]) => needle ? rows.filter(row => `${row.counterparty_name} ${row.reference} ${row.matched_invoice_number}`.toLowerCase().includes(needle)) : rows
  return (
    <FinancePage title="Bankabgleich" hint="Kontoauszug einlesen und Zahlungen den Rechnungen zuordnen" actions={manage && <>
      <input ref={picker} type="file" accept=".pdf,.csv,.xml,.zip" hidden aria-label="Kontoauszug auswählen" onChange={event => { choose(event.target.files?.[0]); event.target.value = '' }} />
      <button type="button" className="btn btn--secondary" disabled={match.isPending} onClick={() => match.mutate()}>{match.isPending ? 'Wird abgeglichen…' : 'Automatisch zuordnen'}</button>
      <button type="button" className="btn btn--primary" disabled={load.isPending} onClick={() => picker.current?.click()}>{load.isPending ? 'Wird eingelesen…' : 'Kontoauszug einlesen'}</button>
    </>}>
      {manage && <p className="module-hint">Lesbar sind PDF, CSV und CAMT (XML oder ZIP). CSV und CAMT sind am genauesten. Bei PDF wird nachgerechnet, ob alle Buchungen zusammen den neuen Kontostand ergeben, sonst wird nichts übernommen. Die Datei verlässt Ihren Server nicht.</p>}
      {load.error && <div className="module-alert" role="alert">{wireError(load.error)}</div>}
      {result && (
        <Card title="Ergebnis des Imports">
          <p>{result.imported} neu eingelesen, {result.duplicates} bereits vorhanden, {result.skipped.length} übersprungen.</p>
          {result.skipped.length > 0 && <ul className="module-history">{result.skipped.map((line, index) => <li key={index}>{line.line > 0 ? `Zeile ${line.line}: ${line.reason}` : line.reason}</li>)}</ul>}
          {result.suspected.length > 0 && <>
            <p className="module-alert" role="alert">Bitte prüfen: Diese Buchungen gibt es nach Tag und Betrag schon, aber mit anderem Text. Sie wurden nicht übernommen.</p>
            <ul className="module-history">{result.suspected.map(row => <li key={row.id}>{showDay(row.booking_date)}, {formatMoney(row.amount)}, {row.counterparty_name || row.reference || 'Ohne Namen'}</li>)}</ul>
            <div className="module-actions"><button type="button" className="btn btn--secondary" disabled={load.isPending || !file} onClick={() => { if (file) load.mutate({ file, force: true }) }}>Trotzdem übernehmen</button></div>
          </>}
        </Card>
      )}
      <div className="module-tabs" role="tablist" aria-label="Kontobewegungen">
        <button type="button" role="tab" aria-selected={!booked} onClick={() => setParams({}, { replace: true })}>Offen</button>
        <button type="button" role="tab" aria-selected={booked} onClick={() => setParams({ view: 'booked' }, { replace: true })}>Verbucht</button>
      </div>
      <div className="module-filters"><Input id="bank-search" type="search" label="Suche" placeholder="Name, Verwendungszweck oder Rechnungsnummer" value={term} onChange={event => setTerm(event.target.value)} /></div>
      <Loaded query={transactions} failed="Kontobewegungen konnten nicht geladen werden">
        {rows => rows.length === 0 ? <EmptyState title={booked ? 'Noch keine verbuchten Zahlungen' : 'Keine offenen Kontobewegungen'} description={booked ? 'Verbuchte Zahlungen erscheinen hier.' : 'Lesen Sie den Kontoauszug Ihrer Bank ein: als PDF, CSV oder CAMT (XML oder ZIP).'} />
          : visible(rows).length === 0 ? <EmptyState title="Keine passenden Kontobewegungen" description="Bitte die Suche ändern." />
            : <TransactionTable rows={visible(rows)} manage={manage} onConfirm={setConfirming} />}
      </Loaded>
      {confirming && <ConfirmMatch transaction={confirming} onClose={() => setConfirming(null)} />}
    </FinancePage>
  )
}

export default BankingPage
