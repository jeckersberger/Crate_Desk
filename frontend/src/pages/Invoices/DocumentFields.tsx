import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { ProjectSelect } from '../../components/ProjectSelect/ProjectSelect'
import { SearchPicker, type PickerItem } from '../../components/SearchPicker/SearchPicker'
import { wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { NewCustomerDialog } from '../Contacts/NewCustomerDialog'
import { AddressFields } from './EInvoiceFields'
import { applyCustomer, inLanguage, loadCustomer, searchCustomers, type CustomerChoice, type DocumentDraft } from './documentDraft'
import { DOCUMENT_LANGUAGES, documentLanguageName } from './documentLanguage'
import { Card } from './financeViews'

export interface FieldsProps { draft: DocumentDraft; onChange: (update: (draft: DocumentDraft) => DocumentDraft) => void }

function CustomerSelect({ draft, onChange }: FieldsProps) {
  const { write } = usePermissions()
  const [creating, setCreating] = useState<string | null>(null)
  const apply = (customer: CustomerChoice) => onChange(current => applyCustomer(current, customer))
  const created = useMutation({ mutationFn: loadCustomer, onSuccess: apply })
  return <>
    <SearchPicker<CustomerChoice | PickerItem> id="customer-select" label="Kunde aus Kontakten" placeholder="Name eingeben – füllt die Felder darunter aus" source={['finance', 'customers']} search={searchCustomers}
      value={draft.customer_id ? { id: draft.customer_id, name: draft.customer_name || 'Zugeordneter Kunde' } : null}
      onChange={customer => customer && 'electronic' in customer ? apply(customer) : onChange(current => ({ ...current, customer_id: null }))}
      create={write ? { label: 'Neuen Kunden anlegen', onCreate: setCreating } : undefined} />
    {created.error && <p role="alert">{wireError(created.error)}</p>}
    {creating !== null && <NewCustomerDialog name={creating} onClose={() => setCreating(null)} onSaved={customer => { setCreating(null); created.mutate(customer.id) }} />}
  </>
}

export function CustomerFields({ draft, onChange, vatId }: FieldsProps & { vatId: boolean }) {
  const field = (name: 'customer_name' | 'customer_email' | 'customer_address' | 'customer_vat_id') => ({
    id: name, value: draft[name], onChange: (event: { target: { value: string } }) => { const { value } = event.target; onChange(current => ({ ...current, [name]: value })) },
  })
  return (
    <Card title="Kunde und Projekt">
      <CustomerSelect draft={draft} onChange={onChange} />
      <div className="module-grid">
        <Input label="Name oder Firma *" maxLength={200} {...field('customer_name')} />
        <Input label="E-Mail" type="email" maxLength={254} {...field('customer_email')} />
        {vatId && <Input label="USt-IdNr. des Kunden" maxLength={20} {...field('customer_vat_id')} />}
      </div>
      {vatId ? <AddressFields draft={draft} onChange={onChange} /> : <TextArea label="Rechnungsanschrift" rows={3} maxLength={500} {...field('customer_address')} />}
      <div className="module-grid">
        <ProjectSelect id="document-project" label="Projekt" value={draft.project} onChange={project => onChange(current => ({ ...current, project }))} />
        <Select id="document-language" label="Sprache des Belegs" options={DOCUMENT_LANGUAGES} value={draft.language} onChange={event => { const { value } = event.target; onChange(current => inLanguage(current, value)) }} />
      </div>
      {draft.language !== 'de' && <p className="module-hint">Überschriften, Einheiten, Datum und Beträge erscheinen auf {documentLanguageName(draft.language)}. Eigene Texte bleiben, wie Sie sie schreiben.</p>}
    </Card>
  )
}

/** Skonto als Angebot an den Kunden: Satz und Frist, beide leer heißt keines. */
export function CashDiscountFields({ draft, onChange }: FieldsProps) {
  return (
    <div className="module-grid">
      <Input id="document-cash-pct" label="Skonto %" inputMode="decimal" placeholder="keines" value={draft.cashPct} onChange={event => { const { value } = event.target; onChange(current => ({ ...current, cashPct: value })) }} />
      <Input id="document-cash-days" label="Skontofrist (Tage)" inputMode="numeric" value={draft.cashDays} onChange={event => { const { value } = event.target; onChange(current => ({ ...current, cashDays: value })) }} />
    </div>
  )
}

/** fixedTax: Folgebelege übernehmen die Steuerregel der ersten Rechnung. */
export function TaxFields({ draft, onChange, fixedTax = false }: FieldsProps & { fixedTax?: boolean }) {
  return (
    <>
      <div className="module-grid">
        <Input id="document-discount" label="Gesamtrabatt %" inputMode="decimal" value={draft.discount} onChange={event => { const { value } = event.target; onChange(current => ({ ...current, discount: value })) }} />
        <Input id="document-vat" label="USt. für neue Positionen %" inputMode="decimal" disabled={draft.taxFree} value={draft.vat} onChange={event => { const { value } = event.target; onChange(current => ({ ...current, vat: value })) }} />
      </div>
      <label className="finance-check">
        <input type="checkbox" checked={draft.taxFree} disabled={fixedTax} onChange={event => {
          const taxFree = event.target.checked, vat = taxFree ? '0' : '19'
          onChange(current => ({ ...current, taxFree, vat, lines: current.lines.map(line => ({ ...line, vat })) }))
        }} />
        Kleinunternehmerregelung (§ 19 UStG), keine Umsatzsteuer
      </label>
    </>
  )
}
