import { useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { ConfirmationDialog, Modal } from '../../components/Modal/Modal'
import { ProjectSelect, type ProjectChoice } from '../../components/ProjectSelect/ProjectSelect'
import { countryName, UNIT_NAMES } from '../../services/eInvoice'
import { expenseCategoryApi } from '../../services/expense'
import { counted, formatPercent } from '../../services/finance'
import { decimalText, incomingInvoicesApi, incomingMoney, incomingType } from '../../services/incomingInvoices'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { validCalendarDate } from '../../services/projectReads'
import { usePermissions } from '../../services/roles'
import type { IncomingAllowance, IncomingInvoiceDetail as Incoming, IncomingParty } from '../../types/incomingInvoice'
import { Card, Fact, FinancePage, Loaded, showDay } from '../Invoices/financeViews'
import { useDownload, useFinanceAction } from '../Invoices/useFinanceAction'

const expenseCount = (count: number) => counted(count, 'Ausgabe', 'Ausgaben')

function AdoptDialog({ invoice, onClose }: { invoice: Incoming; onClose: () => void }) {
  const [category, setCategory] = useState(''), [account, setAccount] = useState(''), [project, setProject] = useState<ProjectChoice | null>(null)
  const categories = useQuery({ queryKey: ['finance', 'expense-categories'], queryFn: expenseCategoryApi.list })
  const parts = invoice.document.taxes.filter(tax => tax.basis + tax.amount !== 0).length
  const adopt = useFinanceAction({
    run: () => incomingInvoicesApi.adopt(invoice.id, { category_id: category, project_id: project?.id ?? '', booking_account: account.trim() }),
    done: saved => `${expenseCount(saved.expense_ids.length)} angelegt`, failed: 'E-Rechnung wurde nicht übernommen', after: onClose,
  })
  const submit = (event: FormEvent) => { event.preventDefault(); adopt.mutate() }
  return (
    <Modal isOpen onClose={adopt.isPending ? () => undefined : onClose} title="Als Ausgabe übernehmen">
      <form className="module-ui" onSubmit={submit}>
        <p className="module-hint">{incomingMoney(invoice.gross, invoice.currency)} von {invoice.seller}. {parts > 1 ? `Wegen ${parts} Steuersätzen entstehen ${parts} Ausgaben.` : 'Es entsteht eine Ausgabe.'} Die Originaldatei wird als Beleg angehängt, die Freigabe erfolgt wie gewohnt.</p>
        <Select id="adopt-category" label="Kategorie" placeholder="Ohne Kategorie" value={category} onChange={event => setCategory(event.target.value)} error={categories.error ? wireError(categories.error) : undefined}
          options={(categories.data ?? []).filter(entry => entry.is_active).map(entry => ({ value: entry.id, label: entry.name }))} />
        <ProjectSelect id="adopt-project" label="Projekt" value={project} onChange={setProject} />
        <Input id="adopt-account" label="Buchungskonto" maxLength={20} value={account} onChange={event => setAccount(event.target.value)} />
        {adopt.error && <div className="module-alert" role="alert">{wireError(adopt.error)}</div>}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose} disabled={adopt.isPending}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={adopt.isPending}>{adopt.isPending ? 'Wird übernommen…' : 'Übernehmen'}</button>
        </div>
      </form>
    </Modal>
  )
}

function Actions({ invoice, manage, onBack }: { invoice: Incoming; manage: boolean; onBack: () => void }) {
  const [dialog, setDialog] = useState<'adopt' | 'delete' | null>(null)
  const close = () => setDialog(null)
  const download = useDownload('Originaldatei konnte nicht geladen werden')
  const remove = useFinanceAction({ run: () => incomingInvoicesApi.remove(invoice.id), done: 'E-Rechnung gelöscht', failed: 'E-Rechnung konnte nicht gelöscht werden', after: onBack })
  const open = manage && invoice.expense_ids.length === 0
  return (
    <>
      {open && <button type="button" className="btn btn--danger" onClick={() => setDialog('delete')}>Löschen</button>}
      <button type="button" className="btn btn--secondary" disabled={download.isPending} onClick={() => download.mutate({ load: () => incomingInvoicesApi.file(invoice.id), name: invoice.file_name })}>Original herunterladen</button>
      {open && !invoice.blocked && <button type="button" className="btn btn--primary" onClick={() => setDialog('adopt')}>Als Ausgabe übernehmen</button>}
      {dialog === 'adopt' && <AdoptDialog invoice={invoice} onClose={close} />}
      <ConfirmationDialog isOpen={dialog === 'delete'} title="E-Rechnung löschen" confirmLabel="E-Rechnung löschen" danger busy={remove.isPending} onClose={close} onConfirm={() => remove.mutate()}>
        Rechnung {invoice.number} von {invoice.seller} wird samt Originaldatei endgültig gelöscht. Empfangene Rechnungen sind in der Regel acht Jahre aufzubewahren; löschen Sie nur Irrläufer.
      </ConfirmationDialog>
    </>
  )
}

function Party({ party }: { party: IncomingParty }) {
  const lines = [party.extra, party.street, `${party.zip} ${party.city}`.trim(), party.country && party.country !== 'DE' ? countryName(party.country) : ''].filter(Boolean)
  const facts: [string, string][] = [['USt-IdNr.', party.vat_id], ['Steuernummer', party.tax_number], ['Ansprechpartner', party.contact_name], ['Telefon', party.contact_phone], ['E-Mail', party.contact_email]]
  return (
    <>
      <div><strong>{party.name}</strong><p className="module-text">{lines.join('\n')}</p></div>
      <dl className="module-facts">{facts.filter(([, value]) => value).map(([label, value]) => <Fact key={label} label={label}>{value}</Fact>)}</dl>
      {party.legal_info && <p className="module-hint module-text">{party.legal_info}</p>}
    </>
  )
}

const allowanceText = (entry: IncomingAllowance, currency: string) => `${entry.charge ? 'Zuschlag' : 'Nachlass'} ${incomingMoney(entry.amount, currency)}${entry.reason ? `, ${entry.reason}` : ''}`
const day = (value: string) => validCalendarDate(value) ? showDay(value) : value

/** Alle Werte stammen aus einer fremden Datei: Sie erscheinen nur als Text, nie als Link oder HTML. */
function Body({ invoice }: { invoice: Incoming }) {
  const { document: content, currency } = invoice, money = (cents: number) => incomingMoney(cents, currency)
  const facts: [string, string][] = [
    ['Art', incomingType(invoice.type_code)], ['Rechnungsdatum', day(invoice.issue_date)], ['Leistungsdatum', content.delivery_date && day(content.delivery_date)], ['Fällig am', invoice.due_date && day(invoice.due_date)],
    ['Unsere Referenz', content.buyer_reference], ['Bestellnummer', content.order_reference], ['Frühere Rechnung', content.preceding.map(entry => entry.number).join(', ')],
    ['Format', `${content.syntax}${content.guideline.includes('xrechnung') ? ', XRechnung' : ''}`], ['Empfangen', formatDateTime(invoice.created_at)], ['Datei', invoice.file_name],
  ]
  const payment: [string, string][] = [['IBAN', content.payment.iban], ['BIC', content.payment.bic], ['Kontoinhaber', content.payment.account_name], ['Verwendungszweck', content.payment.reference]]
  return (
    <>
      {invoice.expense_ids.length > 0 && <p className="finance-note" role="note">Übernommen als {invoice.expense_ids.map((id, index) => <span key={id}>{index > 0 && ', '}<Link to={`/expenses?id=${id}`}>Ausgabe {invoice.expense_ids.length > 1 ? index + 1 : 'öffnen'}</Link></span>)}</p>}
      {invoice.blocked && <p className="finance-note" role="note">{invoice.blocked}</p>}
      {invoice.duplicates > 0 && <div className="module-alert" role="alert">Diese Rechnungsnummer liegt vom selben Rechnungssteller schon vor. Bitte prüfen, damit nichts doppelt bezahlt wird.</div>}
      {invoice.warnings.length > 0 && <div className="module-alert" role="alert"><strong>Beim Nachrechnen aufgefallen:</strong><ul>{invoice.warnings.map((entry, index) => <li key={index}>{entry}</li>)}</ul></div>}
      <div className="finance-columns">
        <div>
          <Card title="Positionen">
            <div className="module-table-wrap"><table className="module-table">
              <thead><tr><th>Beschreibung</th><th className="is-number">Menge</th><th className="is-number">Einzelpreis</th><th className="is-number">USt.</th><th className="is-number">Netto</th></tr></thead>
              <tbody>{content.lines.map((line, index) => (
                <tr key={index}>
                  <td className="module-text">{line.name}{line.description && <small>{line.description}</small>}{line.allowances.map((entry, position) => <small key={position}>{allowanceText(entry, currency)}</small>)}</td>
                  <td className="is-number">{decimalText(line.quantity)} {UNIT_NAMES[line.unit_code] ?? line.unit_code}</td>
                  <td className="is-number">{decimalText(line.unit_price)}</td>
                  <td className="is-number">{formatPercent(line.rate)}</td>
                  <td className="is-number">{money(line.net)}</td>
                </tr>
              ))}</tbody>
            </table></div>
            {content.allowances.map((entry, index) => <p key={index} className="module-hint">{allowanceText(entry, currency)}</p>)}
            <dl className="finance-totals" aria-label="Summen">
              <div><dt>Netto</dt><dd>{money(content.totals.net)}</dd></div>
              {content.taxes.map((tax, index) => <div key={index}><dt>USt. {formatPercent(tax.rate)} auf {money(tax.basis)}</dt><dd>{money(tax.amount)}</dd></div>)}
              <div className="is-sum"><dt>Gesamt</dt><dd>{money(content.totals.gross)}</dd></div>
              {content.totals.prepaid !== 0 && <div><dt>Bereits gezahlt</dt><dd>{money(content.totals.prepaid)}</dd></div>}
              {content.totals.payable !== content.totals.gross && <div><dt>Zu zahlen</dt><dd>{money(content.totals.payable)}</dd></div>}
            </dl>
            {content.taxes.filter(tax => tax.reason).map((tax, index) => <p key={index} className="module-hint">{tax.reason}</p>)}
          </Card>
          {(content.notes.length > 0 || content.terms) && <Card title="Hinweise des Rechnungsstellers">{[...content.notes, content.terms].filter(Boolean).map((note, index) => <p key={index} className="module-text">{note}</p>)}</Card>}
          {content.attachments.length > 0 && <Card title="Anlagen"><p className="module-hint">In der Originaldatei enthalten: {content.attachments.join(', ')}</p></Card>}
        </div>
        <div>
          <Card title="Angaben"><dl className="module-facts">{facts.filter(([, value]) => value).map(([label, value]) => <Fact key={label} label={label}>{value}</Fact>)}</dl></Card>
          <Card title="Rechnungssteller"><Party party={content.seller} /></Card>
          <Card title="Empfänger laut Rechnung"><Party party={content.buyer} /></Card>
          {payment.some(([, value]) => value) && <Card title="Zahlung"><dl className="module-facts">{payment.filter(([, value]) => value).map(([label, value]) => <Fact key={label} label={label}>{value}</Fact>)}</dl></Card>}
        </div>
      </div>
    </>
  )
}

export function IncomingInvoiceDetail({ id, onBack }: { id: string; onBack: () => void }) {
  const { manage } = usePermissions()
  const query = useQuery({ queryKey: ['finance', 'incoming-invoice', id], queryFn: () => incomingInvoicesApi.get(id) })
  const invoice = query.data
  return (
    <FinancePage title={invoice ? `${incomingType(invoice.type_code)} ${invoice.number}` : 'E-Rechnung'} nav={false} hint={<Link to="/expenses?view=incoming">← Alle E-Rechnungen</Link>} actions={invoice && <Actions invoice={invoice} manage={manage} onBack={onBack} />}>
      <Loaded query={query} failed="E-Rechnung konnte nicht geladen werden">{data => <Body invoice={data} />}</Loaded>
    </FinancePage>
  )
}
