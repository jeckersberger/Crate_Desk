import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { COUNTRIES } from '../../../config/countries'
import { configValues } from '../../../services/configValues'
import { schemeChoices } from '../../../services/eInvoice'
import { tenantApi } from '../../../services/tenant'
import { asObject, asText } from '../configObject'
import { SaveFooter, SettingPage } from '../SettingPage'
import '../Settings.scss'

interface CompanyForm {
  name: string; email: string; phone: string
  address_street: string; address_zip: string; address_city: string; address_country: string
  tax_number: string; vat_id: string; trade_register: string; managing_director: string
  contact_name: string; contact_phone: string; contact_email: string; electronic_address: string; electronic_address_scheme: string
  hosting: string; imprint_extra: string; privacy_extra: string
}
/** Angaben, die nur in den Einstellungen stehen und nicht beim Mandanten. */
const DETAILS = ['tax_number', 'vat_id', 'trade_register', 'managing_director', 'contact_name', 'contact_phone', 'contact_email', 'electronic_address', 'electronic_address_scheme'] as const
/** Eigene Texte für Impressum und Datenschutzerklärung. */
const LEGAL = ['hosting', 'imprint_extra', 'privacy_extra'] as const

async function loadCompany(): Promise<CompanyForm> {
  const [tenant, rawDetails, rawLegal] = await Promise.all([tenantApi.current(), configValues.get('company.details'), configValues.get('company.legal')])
  const details = asObject(rawDetails), legal = asObject(rawLegal)
  return {
    name: tenant.name, email: tenant.email, phone: tenant.phone,
    address_street: tenant.address_street, address_zip: tenant.address_zip, address_city: tenant.address_city, address_country: tenant.address_country || 'DE',
    tax_number: asText(details.tax_number) || tenant.tax_number, vat_id: asText(details.vat_id) || tenant.vat_id,
    trade_register: asText(details.trade_register), managing_director: asText(details.managing_director),
    contact_name: asText(details.contact_name), contact_phone: asText(details.contact_phone), contact_email: asText(details.contact_email),
    electronic_address: asText(details.electronic_address), electronic_address_scheme: asText(details.electronic_address_scheme),
    hosting: asText(legal.hosting), imprint_extra: asText(legal.imprint_extra), privacy_extra: asText(legal.privacy_extra),
  }
}

async function saveCompany(form: CompanyForm): Promise<CompanyForm> {
  const { name, email, phone, address_street, address_zip, address_city, address_country, tax_number, vat_id } = form
  const details = asObject(await configValues.get('company.details'))
  // The server validates the tenant, so it goes first: invalid input stores nothing.
  await tenantApi.update({ name, email, phone, address_street, address_zip, address_city, address_country, tax_number, vat_id })
  const texts = Object.fromEntries(DETAILS.map(key => [key, form[key].trim()]))
  if (!texts.electronic_address) texts.electronic_address_scheme = ''
  await configValues.set('company.details', { ...details, ...texts })
  await configValues.set('company.legal', Object.fromEntries(LEGAL.map(key => [key, form[key].trim()])))
  return loadCompany()
}

export default function CompanyPage() {
  const queryClient = useQueryClient()
  const company = useQuery({ queryKey: ['company-settings'], queryFn: loadCompany })
  const [form, setForm] = useState<CompanyForm | null>(null)
  useEffect(() => { if (company.data) setForm(company.data) }, [company.data])
  const save = useMutation({
    mutationFn: saveCompany,
    onSuccess: saved => {
      queryClient.setQueryData(['company-settings'], saved)
      void queryClient.invalidateQueries({ queryKey: ['tenant'] })
      void queryClient.invalidateQueries({ queryKey: ['config'] })
      void queryClient.invalidateQueries({ queryKey: ['public-company'] })
    },
  })
  const change = (key: keyof CompanyForm, value: string) => { save.reset(); setForm(previous => previous && { ...previous, [key]: value }) }
  const field = (key: keyof CompanyForm, label: string, options: { full?: boolean; type?: string; hint?: string } = {}) => form && (
    <div className={`sp-field${options.full ? ' sp-full' : ''}`}>
      <label className="sp-label" htmlFor={`company-${key}`}>{label}</label>
      <input id={`company-${key}`} className="sp-input" type={options.type ?? 'text'} value={form[key]} placeholder={options.hint} onChange={event => change(key, event.target.value)} />
    </div>
  )

  const text = (key: (typeof LEGAL)[number], label: string, hint: string) => form && (
    <div className="sp-field sp-full">
      <label className="sp-label" htmlFor={`company-${key}`}>{label}</label>
      <textarea id={`company-${key}`} className="sp-textarea" maxLength={5000} value={form[key]} placeholder={hint} onChange={event => change(key, event.target.value)} />
    </div>
  )

  return (
    <SettingPage title="Firmendaten" intro="Diese Angaben stehen auf Rechnungen und Angeboten." loading={company.isLoading} loadError={form ? null : company.error} reload={() => void company.refetch()}>
      {form && <>
        <div className="sp-card"><h3 className="sp-card__title">Unternehmen</h3><div className="sp-grid">
          {field('name', 'Unternehmensname', { full: true })}
          {field('managing_director', 'Geschäftsführung')}
          {field('trade_register', 'Handelsregister', { hint: 'z. B. HRB 12345, Amtsgericht München' })}
          {field('tax_number', 'Steuernummer', { hint: 'z. B. 123/456/78901' })}
          {field('vat_id', 'USt-IdNr.', { hint: 'z. B. DE123456789' })}
        </div></div>
        <p className="sp-card">Logo, Farben und Texte Ihrer Angebote und Rechnungen stellen Sie unter <Link to="/settings/document-layouts">Belege gestalten</Link> ein.</p>
        <div className="sp-card"><h3 className="sp-card__title">Anschrift und Kontakt</h3><div className="sp-grid">
          {field('address_street', 'Straße und Hausnummer', { full: true })}
          {field('address_zip', 'PLZ')}
          {field('address_city', 'Ort')}
          <div className="sp-field sp-full">
            <label className="sp-label" htmlFor="company-country">Land</label>
            <select id="company-country" className="sp-select" value={form.address_country} onChange={event => change('address_country', event.target.value)}>
              {!COUNTRIES.some(([code]) => code === form.address_country) && <option value={form.address_country}>{form.address_country}</option>}
              {COUNTRIES.map(([code, label]) => <option key={code} value={code}>{label}</option>)}
            </select>
          </div>
          {field('phone', 'Telefon', { type: 'tel' })}
          {field('email', 'E-Mail', { type: 'email' })}
        </div></div>
        <div className="sp-card"><h3 className="sp-card__title">E-Rechnung</h3>
          <p>Rechnungen an Behörden (XRechnung) brauchen einen Ansprechpartner. Leere Felder für Telefon, E-Mail und elektronische Adresse übernehmen die Angaben von oben.</p>
          <div className="sp-grid">
            {field('contact_name', 'Ansprechpartner für Rechnungen', { full: true, hint: 'z. B. Buchhaltung' })}
            {field('contact_phone', 'Telefon des Ansprechpartners', { type: 'tel' })}
            {field('contact_email', 'E-Mail des Ansprechpartners', { type: 'email' })}
            {field('electronic_address', 'Elektronische Adresse')}
            <div className="sp-field">
              <label className="sp-label" htmlFor="company-electronic-scheme">Art der elektronischen Adresse</label>
              <select id="company-electronic-scheme" className="sp-select" value={form.electronic_address_scheme} disabled={!form.electronic_address.trim()} onChange={event => change('electronic_address_scheme', event.target.value)}>
                <option value="">Bitte wählen</option>
                {schemeChoices(form.electronic_address_scheme).map(scheme => <option key={scheme.value} value={scheme.value}>{scheme.label}</option>)}
              </select>
            </div>
          </div>
        </div>
        <div className="sp-card"><h3 className="sp-card__title">Impressum und Datenschutz</h3>
          <p>Beide Seiten sind ohne Anmeldung sichtbar, zum Beispiel für Kunden mit einem Angebotslink. Anschrift, Kontakt, Geschäftsführung, Handelsregister und USt-IdNr. kommen aus den Feldern oben. Die Texte sind eine Vorlage und ersetzen keine Rechtsberatung.</p>
          <div className="sp-grid">
            {text('hosting', 'Wo läuft CrateDesk?', 'z. B. „Auf einem Server der Beispiel GmbH in Deutschland.“ Leer: Wir betreiben diese Anwendung selbst.')}
            {text('imprint_extra', 'Weitere Angaben im Impressum', 'z. B. Aufsichtsbehörde, Kammer, Hinweis zur Streitbeilegung')}
            {text('privacy_extra', 'Weitere Hinweise zum Datenschutz', 'z. B. Datenschutzbeauftragter, Dienstleister wie ein Tunnel- oder Mailanbieter')}
          </div>
        </div>
        <SaveFooter save={save} problem={!form.name.trim() ? 'Bitte einen Unternehmensnamen eingeben.' : form.electronic_address.trim() && !form.electronic_address_scheme ? 'Bitte die Art der elektronischen Adresse wählen.' : ''} onSave={() => save.mutate(form)} />
      </>}
    </SettingPage>
  )
}
