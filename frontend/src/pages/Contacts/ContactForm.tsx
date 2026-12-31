import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { Modal } from '../../components/Modal/Modal'
import { schemeChoices } from '../../services/eInvoice'
import { CUSTOMER_FIELDS } from '../../services/customers'
import { parsePercent, percentInput } from '../../services/finance'
import { wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { DOCUMENT_LANGUAGES } from '../Invoices/documentLanguage'
import type { Customer, CustomerInput, CustomerTexts } from '../../types/customer'

interface ContactFormProps {
  title: string
  initial: CustomerInput
  save: (input: CustomerInput) => Promise<Customer>
  onSaved: (customer: Customer) => void
  onClose: () => void
}

type TextKey = Exclude<keyof CustomerTexts, 'notes' | 'electronic_address_scheme'>
const MAIN: TextKey[] = ['company_name', 'email', 'phone', 'mobile', 'billing_address_street', 'billing_address_zip', 'billing_address_city', 'billing_address_country']
const MORE: TextKey[] = ['customer_number', 'vat_id', 'tax_number', 'website']
const INVOICING: TextKey[] = ['leitweg_id', 'electronic_address']
const SHIPPING: TextKey[] = ['shipping_address_street', 'shipping_address_zip', 'shipping_address_city', 'shipping_address_country']

export default function ContactForm({ title, initial, save, onSaved, onClose }: ContactFormProps) {
  const { manage } = usePermissions()
  const [form, setForm] = useState(initial)
  const [discount, setDiscount] = useState(initial.discount_bp ? percentInput(initial.discount_bp) : '')
  const discountValue = parsePercent(discount)
  const saving = useMutation({ mutationFn: () => save({ ...form, discount_bp: discountValue ?? initial.discount_bp }), onSuccess: onSaved })
  const field = (key: TextKey) => (
    <Input
      key={key} id={`contact-${key}`} label={key === 'company_name' ? 'Firma oder Name *' : CUSTOMER_FIELDS[key].label} value={form[key]}
      type={key === 'email' ? 'email' : 'text'} maxLength={CUSTOMER_FIELDS[key].max} required={key === 'company_name'} placeholder={key === 'customer_number' ? 'wird automatisch vergeben' : undefined}
      onChange={event => setForm(current => ({ ...current, [key]: event.target.value }))}
    />
  )
  return (
    <Modal isOpen onClose={saving.isPending ? () => undefined : onClose} title={title} size="lg">
      <form className="module-ui" onSubmit={event => { event.preventDefault(); event.stopPropagation(); saving.mutate() }}>
        <div className="module-grid">
          {MAIN.map(field)}
          {manage && <Input id="contact-discount" label="Rabatt auf Mietpreise %" inputMode="decimal" placeholder="0" value={discount} error={discountValue === null ? 'Bitte einen Wert von 0 bis 100 eingeben.' : undefined} onChange={event => setDiscount(event.target.value)} />}
          <Select id="contact-document-language" label="Sprache der Belege" options={DOCUMENT_LANGUAGES} value={form.document_language || 'de'} onChange={event => { const { value } = event.target; setForm(current => ({ ...current, document_language: value })) }} />
        </div>
        <details open={[...MORE, ...SHIPPING].some(key => key !== 'customer_number' && initial[key] !== '')}>
          <summary>Kundennummer, Steuer und Lieferanschrift</summary>
          <div className="module-grid">{[...MORE, ...SHIPPING].map(field)}</div>
        </details>
        <details open={INVOICING.some(key => initial[key] !== '')}>
          <summary>E-Rechnung</summary>
          <p className="module-hint">Behörden nennen Ihnen eine Leitweg-ID. Eine elektronische Adresse ist nur nötig, wenn Rechnungen nicht an die E-Mail-Adresse oben gehen sollen.</p>
          <div className="module-grid">
            {INVOICING.map(field)}
            {form.electronic_address.trim() && <Select id="contact-electronic_address_scheme" label={CUSTOMER_FIELDS.electronic_address_scheme.label} placeholder="Bitte wählen" value={form.electronic_address_scheme} options={schemeChoices(form.electronic_address_scheme)} onChange={event => { const { value } = event.target; setForm(current => ({ ...current, electronic_address_scheme: value })) }} />}
          </div>
        </details>
        <TextArea id="contact-notes" label="Notizen" rows={3} maxLength={CUSTOMER_FIELDS.notes.max} value={form.notes} onChange={event => setForm(current => ({ ...current, notes: event.target.value }))} />
        {saving.error && <p className="module-alert" role="alert">Der Kontakt wurde nicht gespeichert. {wireError(saving.error)}</p>}
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={onClose} disabled={saving.isPending}>Abbrechen</button>
          <button type="submit" className="btn btn--primary" disabled={saving.isPending || !form.company_name.trim() || discountValue === null}>{saving.isPending ? 'Wird gespeichert…' : 'Speichern'}</button>
        </div>
      </form>
    </Modal>
  )
}
