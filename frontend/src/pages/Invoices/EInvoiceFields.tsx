import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { COUNTRY_CHOICES, PAYMENT_MEANS_LABELS, schemeChoices, TAX_EXEMPTION_LABELS } from '../../services/eInvoice'
import { E_INVOICE_FORMAT_LABELS, type EInvoiceData, type EInvoiceFormat, type InvoiceType } from '../../types/invoice'
import type { FieldsProps } from './DocumentFields'
import { hasStreetAddress, needsExemption, previewItems } from './documentDraft'
import { Card } from './financeViews'

const labels = (values: Record<string, string>) => Object.entries(values).map(([value, label]) => ({ value, label }))

/** Verbindet ein Eingabefeld mit einer Angabe der E-Rechnung. */
const binder = ({ draft, onChange }: FieldsProps) => (name: Exclude<keyof EInvoiceData, 'e_invoice_format'>) => ({
  id: name, value: draft.electronic[name],
  onChange: (event: { target: { value: string } }) => { const { value } = event.target; onChange(current => ({ ...current, electronic: { ...current.electronic, [name]: value } })) },
})

/** Getrennte Rechnungsanschrift; die gedruckte Anschrift setzt der Dienst daraus zusammen. */
export function AddressFields(props: FieldsProps) {
  const field = binder(props), { draft } = props
  return (
    <>
      {draft.customer_address && !hasStreetAddress(draft.electronic) && <p className="finance-note" role="note">Bisherige Anschrift: {draft.customer_address.split('\n').join(', ')}. Bitte auf die Felder verteilen; solange sie leer sind, bleibt der alte Text stehen.</p>}
      <div className="module-grid">
        <Input label="Straße und Hausnummer" maxLength={200} {...field('customer_street')} />
        <Input label="Adresszusatz" maxLength={200} {...field('customer_address_extra')} />
        <Input label="PLZ" maxLength={20} {...field('customer_zip')} />
        <Input label="Ort" maxLength={100} {...field('customer_city')} />
        <Select label="Land" placeholder="Bitte wählen" options={COUNTRY_CHOICES} {...field('customer_country')} />
      </div>
    </>
  )
}

export function EInvoiceFields({ type, reverse, ...props }: FieldsProps & { type: InvoiceType; reverse: boolean }) {
  const field = binder(props), { draft, onChange } = props, data = draft.electronic
  if (type === 'proforma') return <Card title="E-Rechnung"><p className="module-hint">Eine Proformarechnung ist keine Rechnung im Sinne des Gesetzes und wird nur als PDF erstellt.</p></Card>
  const authority = data.e_invoice_format === 'xrechnung'
  return (
    <Card title="E-Rechnung">
      <Select id="e_invoice_format" label="Format" value={data.e_invoice_format} options={labels(E_INVOICE_FORMAT_LABELS)}
        onChange={event => { const value = event.target.value as EInvoiceFormat; onChange(current => ({ ...current, electronic: { ...current.electronic, e_invoice_format: value } })) }} />
      <p className="module-hint">{{ '': 'Zwischen inländischen Unternehmen sind E-Rechnungen ab 2027 Pflicht, bei höchstens 800.000 € Vorjahresumsatz ab 2028; Kleinunternehmer sind ausgenommen.', zugferd: 'Sieht aus wie eine normale PDF-Rechnung und lässt sich zugleich maschinell lesen.', xrechnung: 'Maßgeblich ist die XML-Datei, die PDF dient nur zum Lesen. Üblich bei Behörden.' }[data.e_invoice_format]}</p>
      <Input label={authority ? 'Leitweg-ID (oder Kundenreferenz) *' : 'Leitweg-ID'} maxLength={46} helperText={authority ? 'Teilt der Auftraggeber mit, zum Beispiel 04011000-1234512345-06.' : undefined} {...field('leitweg_id')} />
      <Input label="Kundenreferenz" maxLength={100} {...field('customer_reference')} />
      <Input label="Bestellnummer des Kunden" maxLength={100} {...field('purchase_order_number')} />
      <Select label="Zahlungsart" options={labels(PAYMENT_MEANS_LABELS)} {...field('payment_means_code')} />
      <Input label="Elektronische Adresse des Kunden" maxLength={255} helperText="Leer: Es gilt die Leitweg-ID, sonst die E-Mail-Adresse." {...field('customer_electronic_address')} />
      {data.customer_electronic_address.trim() && <Select label="Art der elektronischen Adresse" placeholder="Bitte wählen" options={schemeChoices(data.customer_electronic_address_scheme)} {...field('customer_electronic_address_scheme')} />}
      {needsExemption(previewItems(draft.lines), draft.taxFree || reverse) && <>
        <Select label="Warum 0 % Umsatzsteuer?" placeholder="Bitte wählen" options={labels(TAX_EXEMPTION_LABELS)} {...field('tax_exemption_category')} />
        {data.tax_exemption_category && <Input label={data.tax_exemption_category === 'E' ? 'Befreiungsgrund *' : 'Eigener Hinweistext'} maxLength={500} helperText={data.tax_exemption_category === 'E' ? 'Zum Beispiel: Steuerfrei nach § 4 Nr. 21 UStG.' : 'Leer: Es gilt der übliche Gesetzestext.'} {...field('tax_exemption_reason')} />}
      </>}
    </Card>
  )
}
