import { useEffect, useState } from 'react'
import { keepPreviousData, useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from 'react-router-dom'
import { useAddressFilters } from '../../hooks/useAddressFilters'
import EmptyState from '../../components/EmptyState/EmptyState'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { CUSTOMER_FIELDS, customersApi, emptyCustomer } from '../../services/customers'
import { wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { downloadCSV, formatDateForExport, generateCSV } from '../../utils/csvExport'
import { toast } from '../../utils/toasts'
import { Loaded, Pager } from '../Invoices/financeViews'
import ContactForm from './ContactForm'
import ContactImport from './ContactImport'

const PER_PAGE = 25

function ContactsPage() {
  const navigate = useNavigate()
  const client = useQueryClient()
  const { write } = usePermissions()
  const [params, change] = useAddressFilters()
  const [importing, setImporting] = useState(false)
  const search = params.get('q') ?? ''
  const archived = params.get('archiv') === '1'
  const page = Math.max(1, Number(params.get('page')) || 1)
  const [term, setTerm] = useState(search)
  useEffect(() => {
    if (term.trim() === search) return
    const timer = setTimeout(() => change({ q: term.trim() }), 300)
    return () => clearTimeout(timer)
  })

  const contacts = useQuery({ queryKey: ['customers', { search, archived }, page], queryFn: () => customersApi.list({ search, archived }, page, PER_PAGE), placeholderData: keepPreviousData })
  const download = useMutation({
    mutationFn: () => customersApi.all({ search, archived }),
    onSuccess: rows => downloadCSV(generateCSV(Object.entries(CUSTOMER_FIELDS).map(([key, { label }]) => ({ key, label })), rows), `kontakte_${formatDateForExport()}.csv`),
    onError: error => { toast.error('Kontakte konnten nicht heruntergeladen werden', wireError(error)) },
  })
  const creating = write && params.get('new') === 'true'

  return (
    <div className="module-ui finance-ui">
      <header className="module-head">
        <div><h1>Kontakte</h1><p className="module-hint">Kunden und ihre Ansprechpartner für Projekte, Angebote und Rechnungen</p></div>
        <div className="module-actions">
          <button type="button" className="btn btn--secondary" onClick={() => download.mutate()} disabled={download.isPending || !contacts.data?.total}>{download.isPending ? 'Wird erstellt…' : 'Als CSV herunterladen'}</button>
          {write && <button type="button" className="btn btn--secondary" onClick={() => setImporting(true)}>CSV importieren</button>}
          {write && <button type="button" className="btn btn--primary" onClick={() => change({ new: 'true' })}>+ Neuer Kontakt</button>}
        </div>
      </header>

      <div className="module-filters">
        <Input id="contact-search" type="search" label="Suche" placeholder="Name, Ort, E-Mail oder Ansprechpartner" value={term} maxLength={200} onChange={event => setTerm(event.target.value)} />
        <Select id="contact-state" label="Anzeigen" options={[{ value: '', label: 'Aktive Kontakte' }, { value: '1', label: 'Archivierte Kontakte' }]} value={archived ? '1' : ''} onChange={event => change({ archiv: event.target.value })} />
      </div>

      <Loaded query={contacts} failed="Kontakte konnten nicht geladen werden">
        {data => data.items.length === 0 ? (
          search || archived
            ? <EmptyState compact title="Keine Kontakte gefunden" description={search ? 'Bitte einen anderen Suchbegriff versuchen.' : 'Im Archiv liegt nichts.'} />
            : <EmptyState compact title="Noch keine Kontakte" description="Lege den ersten Kunden an oder übernimm vorhandene Kontakte aus einer CSV-Datei." action={write ? { label: '+ Neuer Kontakt', onClick: () => change({ new: 'true' }) } : undefined} />
        ) : (
          <>
            <div className="module-table-wrap">
              <table className="module-table">
                <thead><tr><th>Name</th><th>E-Mail</th><th>Telefon</th><th>Ort</th></tr></thead>
                <tbody>
                  {data.items.map(contact => (
                    <tr key={contact.id}>
                      <td><Link to={`/contacts/${contact.id}`}>{contact.company_name}</Link>{contact.customer_number && <small>{contact.customer_number}</small>}</td>
                      <td>{contact.email ? <a href={`mailto:${contact.email}`}>{contact.email}</a> : '—'}</td>
                      <td>{contact.phone || contact.mobile || '—'}</td>
                      <td>{[contact.billing_address_zip, contact.billing_address_city].filter(Boolean).join(' ') || '—'}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <Pager page={page} perPage={PER_PAGE} total={data.total} onChange={next => change({ page: String(next) })} />
          </>
        )}
      </Loaded>

      {creating && (
        <ContactForm
          title="Neuer Kontakt" initial={emptyCustomer()} save={customersApi.create} onClose={() => change({ new: '' })}
          onSaved={customer => {
            void client.invalidateQueries({ queryKey: ['customers'] })
            toast.success('Kontakt gespeichert')
            navigate(`/contacts/${customer.id}`, { replace: true })
          }}
        />
      )}
      {importing && <ContactImport onClose={() => setImporting(false)} onImported={() => void client.invalidateQueries({ queryKey: ['customers'] })} />}
    </div>
  )
}

export default ContactsPage
