import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useParams } from 'react-router-dom'
import { ConfirmationDialog } from '../../components/Modal/Modal'
import { PersonalDataDialog } from '../../components/PersonalData/PersonalDataDialog'
import { schemeChoices } from '../../services/eInvoice'
import { customerInput, customersApi } from '../../services/customers'
import { formatPercent } from '../../services/finance'
import { formatDateTime, wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import type { Customer } from '../../types/customer'
import { toast } from '../../utils/toasts'
import { documentLanguageName } from '../Invoices/documentLanguage'
import { Card, Fact, Loaded } from '../Invoices/financeViews'
import ContactForm from './ContactForm'
import { ContactPersons } from './ContactPersons'

const address = (contact: Customer, kind: 'billing' | 'shipping') => [
  contact[`${kind}_address_street`], [contact[`${kind}_address_zip`], contact[`${kind}_address_city`]].filter(Boolean).join(' '), contact[`${kind}_address_country`],
].filter(Boolean)

function Address({ lines }: { lines: string[] }) {
  return <>{lines.map((line, index) => <span key={index}>{index > 0 && <br />}{line}</span>)}</>
}

export default function ContactDetailPage() {
  const { id = '' } = useParams()
  const contact = useQuery({ queryKey: ['customers', id], queryFn: () => customersApi.get(id) })
  return <div className="module-ui finance-ui"><Loaded query={contact} failed="Kontakt konnte nicht geladen werden">{data => <ContactView contact={data} />}</Loaded></div>
}

function ContactView({ contact }: { contact: Customer }) {
  const client = useQueryClient()
  const { write, manage, admin } = usePermissions()
  const [dialog, setDialog] = useState<'edit' | 'archive' | 'privacy' | null>(null)
  const anonymized = contact.anonymized_at !== null
  const done = (message: string) => { setDialog(null); toast.success(message); void client.invalidateQueries({ queryKey: ['customers'] }) }
  const archive = useMutation({ mutationFn: () => customersApi.archive(contact.id), onSuccess: () => done('Kontakt archiviert'), onError: error => { toast.error('Kontakt wurde nicht archiviert', wireError(error)) } })
  const restore = useMutation({ mutationFn: () => customersApi.restore(contact.id), onSuccess: () => done('Kontakt wiederhergestellt'), onError: error => { toast.error('Kontakt wurde nicht wiederhergestellt', wireError(error)) } })
  const billing = address(contact, 'billing'), shipping = address(contact, 'shipping').filter(Boolean)

  return (
    <>
      <header className="module-head">
        <div><h1>{contact.company_name}</h1><p className="module-hint">{contact.customer_number ? `Kundennummer ${contact.customer_number}` : 'Ohne Kundennummer'}{anonymized ? ' · Personendaten entfernt' : !contact.is_active && ' · Archiviert'}</p></div>
        <div className="module-actions">
          <Link className="btn btn--secondary" to="/contacts">Alle Kontakte</Link>
          {admin && !anonymized && <button type="button" className="btn btn--secondary" onClick={() => setDialog('privacy')}>Datenschutz</button>}
          {contact.is_active && manage && <button type="button" className="btn btn--secondary" onClick={() => setDialog('archive')}>Archivieren</button>}
          {contact.is_active && write && <button type="button" className="btn btn--primary" onClick={() => setDialog('edit')}>Bearbeiten</button>}
          {!contact.is_active && !anonymized && write && <button type="button" className="btn btn--primary" onClick={() => restore.mutate()} disabled={restore.isPending}>Wiederherstellen</button>}
        </div>
      </header>
      {contact.anonymized_at && <p className="module-hint">Die Personendaten wurden am {formatDateTime(contact.anonymized_at)} endgültig entfernt. Der Eintrag bleibt für vorhandene Rechnungen und Projekte bestehen und lässt sich nicht mehr ändern.</p>}
      <div className="module-cards">
        <Card title="Erreichbarkeit">
          <dl className="module-facts">
            <Fact label="E-Mail">{contact.email ? <a href={`mailto:${contact.email}`}>{contact.email}</a> : '—'}</Fact>
            <Fact label="Telefon">{contact.phone ? <a href={`tel:${contact.phone}`}>{contact.phone}</a> : '—'}</Fact>
            <Fact label="Mobil">{contact.mobile ? <a href={`tel:${contact.mobile}`}>{contact.mobile}</a> : '—'}</Fact>
            <Fact label="Internetseite">{/^https?:\/\//i.test(contact.website) ? <a href={contact.website} target="_blank" rel="noopener noreferrer">{contact.website}</a> : contact.website || '—'}</Fact>
          </dl>
        </Card>
        <Card title="Anschrift">
          <dl className="module-facts">
            <Fact label="Rechnung">{billing.length ? <Address lines={billing} /> : '—'}</Fact>
            <Fact label="Lieferung">{shipping.length ? <Address lines={shipping} /> : 'Wie Rechnung'}</Fact>
          </dl>
        </Card>
        <Card title="Rabatt, Belege, Steuer und E-Rechnung">
          <dl className="module-facts">
            <Fact label="Rabatt auf Mietpreise">{contact.discount_bp ? formatPercent(contact.discount_bp) : 'Keiner'}</Fact>
            <Fact label="Sprache der Belege">{documentLanguageName(contact.document_language || 'de')}</Fact>
            <Fact label="USt-IdNr.">{contact.vat_id || '—'}</Fact>
            <Fact label="Steuernummer">{contact.tax_number || '—'}</Fact>
            <Fact label="Leitweg-ID">{contact.leitweg_id || '—'}</Fact>
            <Fact label="Elektronische Adresse">{contact.electronic_address ? `${contact.electronic_address}, ${schemeChoices(contact.electronic_address_scheme).find(scheme => scheme.value === contact.electronic_address_scheme)?.label ?? 'ohne Kennung'}` : 'Wie E-Mail'}</Fact>
          </dl>
        </Card>
        {contact.notes && <Card title="Notizen"><p className="module-text">{contact.notes}</p></Card>}
      </div>
      <ContactPersons customerId={contact.id} editable={write && contact.is_active} removable={manage && contact.is_active} />
      <p className="module-hint">Angelegt am {formatDateTime(contact.created_at)}, zuletzt geändert am {formatDateTime(contact.updated_at)}</p>

      {dialog === 'edit' && <ContactForm title="Kontakt bearbeiten" initial={customerInput(contact)} save={input => customersApi.update(contact.id, input)} onSaved={() => done('Kontakt gespeichert')} onClose={() => setDialog(null)} />}
      {dialog === 'privacy' && <PersonalDataDialog target={{ kind: 'customer', id: contact.id, name: contact.company_name }} onClose={() => setDialog(null)} />}
      <ConfirmationDialog isOpen={dialog === 'archive'} title="Kontakt archivieren?" confirmLabel="Archivieren" busy={archive.isPending} onConfirm={() => archive.mutate()} onClose={() => setDialog(null)}>
        <p>„{contact.company_name}“ erscheint danach nicht mehr in Listen und Auswahlfeldern. Projekte und Rechnungen bleiben unverändert, und der Kontakt lässt sich wiederherstellen.</p>
      </ConfirmationDialog>
    </>
  )
}
