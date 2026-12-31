import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { documentTotals, formatMoney, formatPercent, type DocumentTotals } from '../../services/finance'
import { invoicesApi, shownStatus } from '../../services/invoices'
import { usePermissions } from '../../services/roles'
import { INVOICE_TYPE_LABELS, type Advance, type Deduction, type DocumentItem, type Invoice } from '../../types/invoice'
import { Card, InvoiceBadge, invoiceTitle, Loaded, showDay, TotalsList } from './financeViews'
import { useFinanceAction } from './useFinanceAction'

const typeLabel = (type: Deduction['invoice_type']) => type === 'rounding' ? 'Centausgleich' : INVOICE_TYPE_LABELS[type]
const grossOf = (deduction: Deduction) => deduction.groups.reduce((sum, group) => sum + group.net + group.vat, 0)

export function useRelated(invoice: Invoice) {
  return useQuery({ queryKey: ['finance', 'invoice-related', invoice.id], queryFn: () => invoicesApi.related(invoice.id) })
}

export function useAdvances(invoice: Invoice) {
  const { manage } = usePermissions()
  return useQuery({ queryKey: ['finance', 'invoice-advances', invoice.id], queryFn: () => invoicesApi.advances(invoice.id), enabled: manage && invoice.status === 'draft' && invoice.invoice_type === 'invoice' })
}

/** Maßgeblich sind die gespeicherten Summen; Altbelege wurden früher anders gerundet. */
function totalsOf(invoice: Invoice, items: DocumentItem[]): { service: DocumentTotals; rest: DocumentTotals } {
  const service = documentTotals(items, invoice.discount_pct, invoice.kleinunternehmer || invoice.is_reverse_charge)
  const groups = service.groups.map(group => ({ ...group }))
  for (const group of invoice.deductions.flatMap(deduction => deduction.groups)) {
    let left = groups.find(entry => entry.rate === group.rate)
    if (!left) groups.push(left = { rate: group.rate, net: 0, vat: 0 })
    left.net -= group.net
    left.vat -= group.vat
  }
  const net = groups.reduce((sum, group) => sum + group.net, 0), vat = groups.reduce((sum, group) => sum + group.vat, 0)
  if (net === invoice.total_net && vat === invoice.total_vat) return { service, rest: { net, vat, gross: net + vat, groups } }
  return { service, rest: { net: invoice.total_net, vat: invoice.total_vat, gross: invoice.total_gross, groups: [{ rate: invoice.vat_rate, net: invoice.total_net, vat: invoice.total_vat }] } }
}

/** Summen eines Belegs; bei der Schlussrechnung volle Leistung, Abschläge und Rest wie im PDF. */
export function InvoiceTotals({ invoice, items, children }: { invoice: Invoice; items: DocumentItem[]; children?: React.ReactNode }) {
  const { service, rest } = totalsOf(invoice, items), taxFree = invoice.kleinunternehmer || invoice.is_reverse_charge
  const listed = invoice.deductions.filter(deduction => deduction.invoice_type !== 'rounding')
  if (listed.length === 0) return <TotalsList totals={rest} discount={invoice.discount_pct}>{children}</TotalsList>
  return (
    <TotalsList totals={service} discount={invoice.discount_pct} sumLabel="Gesamte Leistung">
      {listed.map(deduction => (
        <div key={deduction.invoice_id ?? deduction.number} className="finance-deduction">
          <dt>abzgl. {typeLabel(deduction.invoice_type)} {deduction.invoice_id ? <Link to={`/invoices/${deduction.invoice_id}`}>{deduction.number}</Link> : deduction.number} vom {showDay(deduction.date)}
            {deduction.groups.map(group => <small key={group.rate}>Netto {formatMoney(-group.net)}{!taxFree && `, USt. ${formatPercent(group.rate)} ${formatMoney(-group.vat)}`}</small>)}</dt>
          <dd>{formatMoney(-grossOf(deduction))}</dd>
        </div>
      ))}
      <div><dt>Rest netto</dt><dd>{formatMoney(rest.net)}</dd></div>
      {rest.groups.filter(group => group.rate > 0).map(group => <div key={group.rate}><dt>USt. {formatPercent(group.rate)} auf {formatMoney(group.net)}</dt><dd>{formatMoney(group.vat)}</dd></div>)}
      <div className="is-sum"><dt>Restbetrag</dt><dd>{formatMoney(rest.gross)}</dd></div>
      {children}
    </TotalsList>
  )
}

/** Alle Belege, die auf diesen verweisen oder auf die er verweist. */
export function RelatedInvoices({ invoice }: { invoice: Invoice }) {
  const related = useRelated(invoice)
  if (related.data?.length === 0) return null
  return (
    <Card title="Verknüpfte Belege">
      <Loaded query={related} failed="Verknüpfte Belege konnten nicht geladen werden">
        {rows => <ul className="module-history">{rows.map(row => (
          <li key={row.id}>
            <strong><Link to={`/invoices/${row.id}`}>{invoiceTitle(row)}</Link></strong>
            <span>{INVOICE_TYPE_LABELS[row.invoice_type]} vom {showDay(row.invoice_date)}, {formatMoney(row.total_gross)}</span>
            <span><InvoiceBadge status={shownStatus(row)} /></span>
          </li>
        ))}</ul>}
      </Loaded>
      {invoice.status === 'draft' && invoice.invoice_type === 'invoice' && <p className="module-hint">Dieser Entwurf ist die Grundlage der verknüpften Belege und wird selbst nicht verschickt.</p>}
    </Card>
  )
}

function AdvanceList({ advances }: { advances: Advance[] }) {
  return (
    <ul className="finance-advances">{advances.map(advance => (
      <li key={advance.invoice_id}>{typeLabel(advance.invoice_type)} {advance.number} vom {showDay(advance.date)}: {formatMoney(grossOf(advance))}{advance.credited > 0 && `, davon ${formatMoney(advance.credited)} gutgeschrieben`}{advance.open > 0 && `, davon ${formatMoney(advance.open)} noch nicht bezahlt`}</li>
    ))}</ul>
  )
}

interface DialogProps { invoice: Invoice; onClose: () => void }

export function FinalDialog({ invoice, advances, onClose, onDone }: DialogProps & { advances: Advance[]; onDone: (final: Invoice) => void }) {
  const create = useFinanceAction({ run: () => invoicesApi.createFinal(invoice.id), done: 'Schlussrechnung als Entwurf angelegt', failed: 'Schlussrechnung konnte nicht angelegt werden', after: onDone })
  const rest = advances.reduce((sum, advance) => sum - grossOf(advance) + advance.credited, invoice.total_gross)
  return (
    <ConfirmationDialog isOpen title="Schlussrechnung erstellen" confirmLabel="Entwurf anlegen" busy={create.isPending} onClose={onClose} onConfirm={() => create.mutate()}>
      <p>Die Schlussrechnung zeigt die volle Leistung über {formatMoney(invoice.total_gross)} und zieht diese Belege ab:</p>
      <AdvanceList advances={advances} />
      <p><strong>Restbetrag: {formatMoney(rest)}</strong></p>
      {advances.some(advance => advance.open > 0) && <p>Offene Abschläge bleiben fällig und werden weiter für sich bezahlt.</p>}
      {rest < 0 && <p>Die Abschläge waren höher als die Leistung. Den Unterschied zahlen Sie dem Kunden gesondert zurück.</p>}
    </ConfirmationDialog>
  )
}

export function CreditDialog({ invoice, onClose, onDone }: DialogProps & { onDone: (credit: Invoice) => void }) {
  const create = useFinanceAction({ run: () => invoicesApi.createCreditNote(invoice.id), done: 'Gutschrift als Entwurf angelegt', failed: 'Gutschrift konnte nicht angelegt werden', after: onDone })
  return (
    <ConfirmationDialog isOpen title={`Gutschrift zu ${invoiceTitle(invoice)}`} confirmLabel="Entwurf anlegen" busy={create.isPending} onClose={onClose} onConfirm={() => create.mutate()}>
      <p>Es entsteht ein Entwurf über {formatMoney(invoice.total_gross - invoice.amount_credited)}. Dort kürzen oder entfernen Sie Positionen, bis nur noch der Teil übrig ist, den der Kunde nicht bezahlen muss.</p>
      {invoice.amount_paid > 0 && <p>Auf die Rechnung wurden bereits {formatMoney(invoice.amount_paid)} gezahlt. Eine Rückzahlung veranlassen Sie selbst.</p>}
    </ConfirmationDialog>
  )
}

const amountLabels: Partial<Record<Invoice['invoice_type'], string>> = { final: 'Die Schlussrechnung mit einem Restbetrag von', credit_note: 'Die Gutschrift über' }

export function FinalizeDialog({ invoice, missing, advances, onClose }: DialogProps & { missing: string[]; advances: Advance[] }) {
  const [separate, setSeparate] = useState(false)
  const finalize = useFinanceAction({ run: () => invoicesApi.finalize(invoice.id, separate), done: next => `${INVOICE_TYPE_LABELS[next.invoice_type]} ${next.invoice_number} abgeschlossen`, failed: 'Rechnung konnte nicht abgeschlossen werden', after: onClose })
  return (
    <ConfirmationDialog isOpen title="Rechnung abschließen" confirmLabel="Verbindlich abschließen" busy={finalize.isPending} incomplete={advances.length > 0 && !separate} onClose={onClose} onConfirm={() => finalize.mutate()}>
      <p>{amountLabels[invoice.invoice_type] ?? 'Die Rechnung über'} {formatMoney(invoice.total_gross)} erhält eine fortlaufende Nummer und kann danach nicht mehr geändert oder gelöscht werden.</p>
      {missing.length > 0 && <p><strong>Es fehlen noch Angaben: </strong>{missing.join(', ')}.</p>}
      {advances.length > 0 && <>
        <p><strong>In diesem Projekt sind schon Abschläge berechnet:</strong></p>
        <AdvanceList advances={advances} />
        <p>Gehören sie zu dieser Leistung, erstellen Sie bitte eine Schlussrechnung. Sonst bezahlt der Kunde doppelt.</p>
        <label className="finance-check"><input type="checkbox" checked={separate} onChange={event => setSeparate(event.target.checked)} />Diese Rechnung betrifft eine andere Leistung</label>
      </>}
    </ConfirmationDialog>
  )
}
