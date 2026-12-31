import { useState, type FormEvent } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Input } from '../../../components/Form/Input'
import { Select } from '../../../components/Form/Select'
import { Modal } from '../../../components/Modal/Modal'
import { addDays, formatPercent, parsePercent, percentInput, today } from '../../../services/finance'
import { lendingService, loanKeys, refKey } from '../../../services/loans'
import { wireError } from '../../../services/moduleWire'
import { loadCustomers } from '../../../services/projects'
import type { Partner } from '../../../types/federation'
import type { PartnerTerms } from '../../../types/loan'
import type { CustomerRef } from '../../../types/projectCreation'
import { toast } from '../../../utils/toasts'
import { Loaded, Pager } from '../../Invoices/financeViews'
import { PartnerCustomer } from '../loans/PartnerCustomer'
import { priceText } from '../loans/loanText'
import { readPeriod } from '../loans/period'
import { PeriodFields } from '../loans/PeriodFields'

function TermsForm({ partner, terms, linked, onClose }: { partner: Partner; terms: PartnerTerms; linked: CustomerRef | null; onClose: () => void }) {
  const client = useQueryClient()
  const [mode, setMode] = useState(terms.price_on_request ? 'request' : 'discount'), [discount, setDiscount] = useState(percentInput(terms.discount_bp))
  const [customer, setCustomer] = useState(linked), [problem, setProblem] = useState('')
  const save = useMutation({
    mutationFn: (input: PartnerTerms) => lendingService.saveTerms(partner.id, input),
    onSuccess: async () => { toast.success('Bedingungen gespeichert', partner.partner_name); await client.invalidateQueries({ queryKey: ['federation'] }); onClose() },
    onError: error => setProblem(wireError(error)),
  })
  const submit = (event: FormEvent) => {
    event.preventDefault()
    const percent = mode === 'request' ? 0 : parsePercent(discount)
    if (percent === null) return setProblem('Bitte einen Nachlass von 0 bis 100 Prozent angeben.')
    save.mutate({ discount_bp: percent, price_on_request: mode === 'request', customer_id: customer?.id ?? null })
  }
  return (
    <form className="module-ui" onSubmit={submit} noValidate>
      {problem && <p className="module-alert" role="alert">{problem}</p>}
      <div>
        <Select id="terms-mode" label="Welche Preise sieht der Partner?" value={mode} onChange={event => setMode(event.target.value)} options={[{ value: 'discount', label: 'Unsere Mietpreise, auf Wunsch mit Nachlass' }, { value: 'request', label: 'Keine, sondern „Preis auf Anfrage“' }]} />
        {mode === 'discount' && <Input id="terms-discount" label="Nachlass in Prozent" inputMode="decimal" value={discount} onChange={event => setDiscount(event.target.value)} />}
        <p className="module-hint">Ein fester Tagespreis an einer Freigabe geht immer vor.</p>
        <PartnerCustomer partnerName={partner.partner_name} value={customer} onChange={setCustomer} />
        <p className="module-hint">Auf diesen Kunden laufen Angebot und Rechnung, wenn Sie {partner.partner_name} etwas zusagen.</p>
      </div>
      <div className="module-actions">
        <button type="button" className="btn btn--secondary" disabled={save.isPending} onClick={onClose}>Abbrechen</button>
        <button type="submit" className="btn btn--primary" disabled={save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Speichern'}</button>
      </div>
    </form>
  )
}

function TermsDialog({ partner, onClose }: { partner: Partner; onClose: () => void }) {
  // Der verknüpfte Kunde kann inzwischen gelöscht sein; dann wird neu gewählt.
  const query = useQuery({
    queryKey: [...loanKeys.terms(partner.id), 'edit'], staleTime: 0, gcTime: 0,
    queryFn: async () => { const terms = await lendingService.terms(partner.id); return { terms, linked: terms.customer_id ? (await loadCustomers([terms.customer_id]))[terms.customer_id] ?? null : null } },
  })
  return <Modal isOpen onClose={onClose} title={`Bedingungen für ${partner.partner_name}`}>
    <Loaded query={query} failed="Die Bedingungen konnten nicht geladen werden">{data => <TermsForm partner={partner} {...data} onClose={onClose} />}</Loaded>
  </Modal>
}

const PREVIEW_PAGE = 25

/** Genau die Antwort, die der Partner bei einer Suche bekäme. */
function PreviewDialog({ partner, onClose }: { partner: Partner; onClose: () => void }) {
  const [period, setPeriod] = useState({ from: today(), fromTime: '', until: addDays(today(), 1), untilTime: '' })
  const [quantity, setQuantity] = useState('1'), [search, setSearch] = useState(''), [page, setPage] = useState(1)
  let range: { from: string; until: string } | null = null, problem = ''
  try { range = readPeriod(period) } catch (error) { problem = wireError(error) }
  const count = Number(quantity), valid = !!range && Number.isInteger(count) && count >= 1 && count <= 1000
  const request = { from: range?.from ?? '', until: range?.until ?? '', search: search.trim(), quantity: count, page }
  const query = useQuery({ queryKey: ['federation', 'preview', partner.id, request], queryFn: () => lendingService.preview(partner.id, request), enabled: valid, retry: false })
  return (
    <Modal isOpen onClose={onClose} title={`Das sieht ${partner.partner_name}`} size="lg">
      <div className="module-ui">
        <div className="module-grid">
          <PeriodFields id="preview" value={period} onChange={value => { setPeriod(value); setPage(1) }} />
          <Input id="preview-search" type="search" label="Suche" maxLength={100} value={search} onChange={event => { setSearch(event.target.value); setPage(1) }} />
          <Input id="preview-quantity" type="number" min={1} max={1000} label="Menge" value={quantity} onChange={event => { setQuantity(event.target.value); setPage(1) }} />
        </div>
        {!valid ? <p className="module-alert" role="alert">{problem || 'Bitte eine Menge von 1 bis 1000 angeben.'}</p>
          : <Loaded query={query} failed="Die Vorschau konnte nicht geladen werden">{data => data.items.length === 0 ? <p className="module-hint">{search.trim() ? 'Zu dieser Suche findet der Partner nichts.' : 'Der Partner findet nichts. Geben Sie zuerst etwas frei.'}</p> : <>
              <div className="module-table-wrap"><table className="module-table">
                <thead><tr><th>Gerät</th><th className="is-number">Frei</th><th className="is-number">Preis je Stück netto</th></tr></thead>
                <tbody>{data.items.map(item => <tr key={refKey(item)}>
                  <td>{item.name}{item.contents.length > 0 && <small>{item.contents.map(content => `${content.quantity} × ${content.name}`).join(', ')}</small>}</td>
                  <td className="is-number">{item.available} von {item.quantity} {item.unit}</td><td className="is-number">{priceText(item.price)}</td></tr>)}</tbody>
              </table></div>
              <Pager page={page} perPage={PREVIEW_PAGE} total={data.total} onChange={setPage} />
            </>}</Loaded>}
        <p className="module-hint">Mehr als die gesuchte Menge erfährt der Partner nie. Kunden, Projekte, Lagerplätze und Einkaufspreise bleiben bei Ihnen.</p>
      </div>
    </Modal>
  )
}

export function PartnerSharing({ partner }: { partner: Partner }) {
  const [open, setOpen] = useState<'terms' | 'preview' | null>(null)
  const terms = useQuery({ queryKey: loanKeys.terms(partner.id), queryFn: () => lendingService.terms(partner.id) })
  return (
    <article className="module-card" aria-label={partner.partner_name}>
      <h3>{partner.partner_name}</h3>
      <p>{terms.data ? terms.data.price_on_request ? 'Preis auf Anfrage' : terms.data.discount_bp ? `${formatPercent(terms.data.discount_bp)} Nachlass` : 'Übliche Mietpreise' : terms.error ? wireError(terms.error) : '…'}</p>
      {terms.data?.customer_id === null && <p className="module-hint">Noch mit keinem Kunden verknüpft</p>}
      <div className="module-actions">
        <button type="button" className="btn btn--secondary btn--sm" onClick={() => setOpen('terms')}>Preise und Kunde</button>
        <button type="button" className="btn btn--secondary btn--sm" onClick={() => setOpen('preview')}>{`Das sieht ${partner.partner_name}`}</button>
      </div>
      {open === 'terms' && <TermsDialog partner={partner} onClose={() => setOpen(null)} />}
      {open === 'preview' && <PreviewDialog partner={partner} onClose={() => setOpen(null)} />}
    </article>
  )
}
