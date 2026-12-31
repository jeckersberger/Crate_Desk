import { useState, type FormEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useNavigate, useParams, useSearchParams } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { addDays, financeDefaults, formatMoney, today } from '../../services/finance'
import { invoicesApi } from '../../services/invoices'
import { wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { INVOICE_TYPE_LABELS, type Invoice, type InvoiceInput, type InvoiceType } from '../../types/invoice'
import { CashDiscountFields, CustomerFields, TaxFields } from './DocumentFields'
import { draftFrom, draftFromProject, emptyDraft, readInvoiceDraft, type DocumentDraft } from './documentDraft'
import { LinesEditor } from './LinesEditor'
import { EInvoiceFields } from './EInvoiceFields'
import { Card, FinancePage, Loaded, showDay } from './financeViews'
import { useFinanceAction } from './useFinanceAction'

interface InvoiceDraft { document: DocumentDraft; type: InvoiceType; invoice_date: string; due_date: string; performance_date: string; reverse: boolean; hint: string }

/** Erklärt bei Gutschrift und Schlussrechnung, woran sich die Positionen messen. */
async function followUpHint(invoice: Invoice): Promise<string> {
  if (invoice.invoice_type === 'final') return 'Hier steht die volle Leistung. Die Abschläge werden beim Speichern automatisch abgezogen.'
  if (invoice.invoice_type !== 'credit_note' || !invoice.original_invoice_id) return ''
  const original = await invoicesApi.get(invoice.original_invoice_id)
  return `Gutschrift zu ${original.invoice_number} vom ${showDay(original.invoice_date)}: Tragen Sie ein, was der Kunde nicht bezahlen muss, höchstens ${formatMoney(original.total_gross - original.amount_credited)}. Positionen dürfen Sie kürzen oder entfernen.`
}

async function loadDraft(id: string | undefined, projectId: string | null): Promise<InvoiceDraft> {
  if (id) {
    const [invoice, items] = await Promise.all([invoicesApi.get(id), invoicesApi.items(id)])
    if (invoice.status !== 'draft') throw new Error('Diese Rechnung ist abgeschlossen und kann nicht mehr geändert werden.')
    return { document: draftFrom(invoice, items), type: invoice.invoice_type, invoice_date: invoice.invoice_date, due_date: invoice.due_date, performance_date: invoice.performance_date, reverse: invoice.is_reverse_charge, hint: await followUpHint(invoice) }
  }
  const defaults = await financeDefaults(), day = today()
  const blank = emptyDraft(defaults.taxFree, defaults)
  const project = projectId ? await draftFromProject(blank, projectId) : null
  return { document: project?.draft ?? blank, type: 'invoice', invoice_date: day, due_date: addDays(day, defaults.termDays), performance_date: project?.end ?? '', reverse: false, hint: project?.hint ?? '' }
}

const newTypes: InvoiceType[] = ['invoice', 'advance', 'proforma']

function InvoiceForm({ id, initial }: { id?: string; initial: InvoiceDraft }) {
  const navigate = useNavigate()
  const [document, setDocument] = useState(initial.document)
  const [type, setType] = useState(initial.type)
  const [dates, setDates] = useState({ invoice_date: initial.invoice_date, due_date: initial.due_date, performance_date: initial.performance_date })
  const [reverse, setReverse] = useState(initial.reverse)
  const [problem, setProblem] = useState('')
  const payable = type !== 'credit_note' && type !== 'proforma', followUp = type === 'final' || type === 'credit_note'
  const save = useFinanceAction({
    run: (input: InvoiceInput) => id ? invoicesApi.update(id, input) : invoicesApi.create(input),
    done: 'Rechnungsentwurf gespeichert', failed: 'Rechnung konnte nicht gespeichert werden',
    after: invoice => navigate(`/invoices/${invoice.id}`),
  })
  const day = (name: keyof typeof dates) => ({ id: name, type: 'date', value: dates[name], onChange: (event: { target: { value: string } }) => { const { value } = event.target; setDates(current => ({ ...current, [name]: value })) } })

  const submit = (event: FormEvent) => {
    event.preventDefault()
    setProblem('')
    try {
      if (!dates.invoice_date) throw new Error('Bitte das Rechnungsdatum angeben.')
      if (!dates.due_date || dates.due_date < dates.invoice_date) throw new Error('Die Fälligkeit darf nicht vor dem Rechnungsdatum liegen.')
      const input = readInvoiceDraft(payable ? document : { ...document, cashPct: '', cashDays: '' }, reverse)
      if (input.cash_discount_days && addDays(dates.invoice_date, input.cash_discount_days) > dates.due_date) throw new Error('Die Skontofrist darf nicht nach der Fälligkeit enden.')
      save.mutate({ ...input, ...dates, invoice_type: type })
    } catch (error) { setProblem(wireError(error)) }
  }

  return (
    <form className="module-ui finance-ui" onSubmit={submit} noValidate>
      {initial.hint && <p className="finance-note" role="note">{initial.hint}</p>}
      <div className="finance-columns">
        <div>
          <CustomerFields draft={document} onChange={setDocument} vatId />
          <LinesEditor draft={document} onChange={setDocument} reverseCharge={reverse} />
        </div>
        <div>
          <Card title="Rechnungsangaben">
            <Select id="invoice_type" label="Art" value={type} disabled={!!id} options={(id ? [type] : newTypes).map(value => ({ value, label: INVOICE_TYPE_LABELS[value] }))} onChange={event => setType(event.target.value as InvoiceType)} />
            {!id && <p className="module-hint">Eine Gutschrift erstellen Sie in der Rechnung, die sie korrigiert.</p>}
            <Input label="Rechnungsdatum *" {...day('invoice_date')} />
            <Input label="Fällig am *" {...day('due_date')} />
            {payable && <CashDiscountFields draft={document} onChange={setDocument} />}
            <Input label="Leistungsdatum" helperText="Leer: Beim Abschluss gilt das Rechnungsdatum." {...day('performance_date')} />
            <TaxFields draft={document} fixedTax={followUp} onChange={update => { const next = update(document); setDocument(next); if (next.taxFree) setReverse(false) }} />
            <label className="finance-check"><input type="checkbox" checked={reverse} disabled={document.taxFree || followUp} onChange={event => setReverse(event.target.checked)} />Steuerschuldnerschaft des Leistungsempfängers (Reverse Charge)</label>
            {reverse && <p className="module-hint">USt-IdNr. und Land des Kunden bestimmen Steuerhinweis und Erlöskonto; bei Kunden im Drittland heißt der Hinweis „im Inland nicht steuerbar“.</p>}
            <TextArea id="invoice-notes" label="Hinweise auf der Rechnung" rows={4} maxLength={5000} value={document.notes} onChange={event => { const { value } = event.target; setDocument(current => ({ ...current, notes: value })) }} />
          </Card>
          <EInvoiceFields draft={document} onChange={setDocument} type={type} reverse={reverse} />
          <p className="module-hint">Die Rechnungsnummer wird erst beim Abschließen vergeben. Danach sind Änderungen nur noch über ein Storno möglich.</p>
          {problem && <div className="module-alert" role="alert">{problem}</div>}
          {save.error && !problem && <div className="module-alert" role="alert">{wireError(save.error)}</div>}
          <div className="module-actions">
            <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={() => navigate(id ? `/invoices/${id}` : '/invoices')}>Abbrechen</button>
            <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Entwurf speichern'}</button>
          </div>
        </div>
      </div>
    </form>
  )
}

function InvoiceEditor() {
  const { id } = useParams()
  const [params] = useSearchParams()
  const { manage } = usePermissions()
  const projectId = id ? null : params.get('project')
  // Eigener Schlüssel ohne "finance": Das Neuladen nach dem Speichern darf Eingaben nicht ersetzen.
  const draft = useQuery({ queryKey: ['invoice-draft', id ?? 'new', projectId], queryFn: () => loadDraft(id, projectId), enabled: manage, gcTime: 0, staleTime: Infinity, refetchOnWindowFocus: false })
  return (
    <FinancePage title={id ? `${INVOICE_TYPE_LABELS[draft.data?.type ?? 'invoice']} bearbeiten` : 'Neue Rechnung'} nav={false}>
      {manage ? <Loaded query={draft} failed="Rechnung kann nicht bearbeitet werden">{initial => <InvoiceForm key={id ?? projectId ?? 'new'} id={id} initial={initial} />}</Loaded>
        : <div className="module-alert" role="alert">Rechnungen dürfen nur Administratoren und Manager bearbeiten.</div>}
    </FinancePage>
  )
}

export default InvoiceEditor
