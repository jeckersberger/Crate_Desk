import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { TextArea } from '../../components/Form/TextArea'
import { wireError } from '../../services/moduleWire'
import { usePermissions } from '../../services/roles'
import { shopStaffApi, shopStaffKey, type ShopSetup } from '../../services/shopStaff'
import { copyText } from '../../utils/copyText'
import { toast } from '../../utils/toasts'
import { Card, Loaded } from '../Invoices/financeViews'
import { DeliveryPricingFields, pricingForm, readPricing } from './DeliveryPricing'

const count = (text: string, least: number, most: number) => /^\d{1,5}$/.test(text.trim()) && Number(text) >= least && Number(text) <= most ? Number(text) : null

function SettingsForm({ setup, admin }: { setup: ShopSetup; admin: boolean }) {
  const client = useQueryClient()
  const [form, setForm] = useState<ShopSetup>(setup)
  const [lead, setLead] = useState(String(setup.lead_hours)), [days, setDays] = useState(String(setup.max_days)), [keep, setKeep] = useState(String(setup.retention_days))
  const [delivery, setDelivery] = useState(() => pricingForm(setup.delivery_pricing)), pricing = readPricing(delivery, setup.delivery_pricing)
  const change = (values: Partial<ShopSetup>) => { setForm(current => ({ ...current, ...values })); save.reset() }
  const save = useMutation({ mutationFn: shopStaffApi.saveSettings, onSuccess: next => { client.setQueryData([...shopStaffKey, 'settings'], next); setForm(next) } })
  const link = `${window.location.origin}/shop`
  const leadHours = count(lead, 0, 8760), maxDays = count(days, 1, 366), retention = count(keep, 1, 3650)
  const problem = !form.pickup && !form.delivery ? 'Bitte Abholung, Lieferung oder beides anbieten.' : form.mode === 'order' && !form.show_prices ? 'Verbindliche Bestellungen brauchen sichtbare Preise.' : leadHours === null || maxDays === null || retention === null ? 'Bitte die rot markierten Zahlen prüfen.' : form.delivery ? pricing.problem : ''
  const toggle = (key: 'show_prices' | 'pickup' | 'delivery', label: string, hint: string) => <label className="webshop-toggle"><input type="checkbox" checked={form[key]} onChange={event => change({ [key]: event.target.checked })} /><span>{label}<small>{hint}</small></span></label>
  return (
    <form onSubmit={event => { event.preventDefault(); if (!problem) save.mutate({ ...form, lead_hours: leadHours!, max_days: maxDays!, retention_days: retention!, delivery_pricing: form.delivery ? pricing.value : setup.delivery_pricing }) }}>
      <fieldset className="webshop-form" disabled={!admin || save.isPending}>
        {!admin && <p className="module-hint">Die Einstellungen kann nur ein Administrator ändern.</p>}
        <Card title="Shop öffnen">
          {setup.obstacle && <p className="module-alert">{setup.obstacle} <Link to="/settings/company">Zu den Firmendaten</Link></p>}
          <label className="webshop-toggle"><input type="checkbox" checked={form.enabled} disabled={!form.enabled && !!setup.obstacle} onChange={event => change({ enabled: event.target.checked })} /><span>Der Shop ist für alle geöffnet<small>Ohne Haken ist unter der Adresse nichts zu sehen.</small></span></label>
          <div className="webshop-link"><code>{link}</code>
            <button type="button" className="btn btn--secondary btn--sm" onClick={async () => { if (await copyText(link)) toast.success('Link kopiert'); else toast.info('Bitte den Link von Hand kopieren') }}>Link kopieren</button></div>
          <p className="module-hint">Im Shop erscheint nur, was unter <Link to="/webshop/angebot">Was steht im Shop</Link> eingeschaltet ist. Bitte prüfen Sie vor dem Öffnen auch <Link to="/impressum">Impressum</Link> und <Link to="/datenschutz">Datenschutzerklärung</Link>.</p>
        </Card>
        <Card title="Was der Kunde abschickt">
          <div className="webshop-choice" role="radiogroup" aria-label="Was der Kunde abschickt">
            <label><input type="radio" name="mode" checked={form.mode === 'request'} onChange={() => change({ mode: 'request' })} /><span>Unverbindliche Anfrage<small>Der Kunde fragt an, Sie antworten mit einem Angebot oder einer Zusage.</small></span></label>
            <label><input type="radio" name="mode" checked={form.mode === 'order'} onChange={() => change({ mode: 'order' })} /><span>Zahlungspflichtige Bestellung<small>Der Kunde bestellt zum angezeigten Preis. Geht nur mit Artikeln, die einen festen Preis haben.</small></span></label>
          </div>
          <p className="module-hint">In beiden Fällen kommt der Mietvertrag erst zustande, wenn Sie bestätigen. Vorher wird nichts reserviert.</p>
        </Card>
        <Card title="Preise und Übergabe">
          {toggle('show_prices', 'Preise zeigen', 'Berechnet für den gewählten Zeitraum nach Ihren Mietpreisen, als Endpreis. Ohne Haken steht überall „Preis auf Anfrage“.')}
          {toggle('pickup', 'Abholung anbieten', 'Der Kunde holt bei Ihnen ab.')}
          {toggle('delivery', 'Lieferung anbieten', 'Der Kunde gibt eine Lieferadresse an.')}
          {form.delivery && <DeliveryPricingFields form={delivery} onChange={next => { setDelivery(next); save.reset() }} />}
          <div className="module-grid">
            <Input label="Mindestvorlauf in Stunden" inputMode="numeric" value={lead} error={leadHours === null ? 'Bitte 0 bis 8760 angeben.' : undefined} onChange={event => { setLead(event.target.value); save.reset() }} helperText="So lange vorher muss bestellt werden." />
            <Input label="Höchste Mietdauer in Tagen" inputMode="numeric" value={days} error={maxDays === null ? 'Bitte 1 bis 366 angeben.' : undefined} onChange={event => { setDays(event.target.value); save.reset() }} />
          </div>
        </Card>
        <Card title="Texte">
          <TextArea label="Begrüßung (freiwillig)" rows={3} maxLength={2000} value={form.greeting} onChange={event => change({ greeting: event.target.value })} />
          <TextArea label="Mietbedingungen (freiwillig)" rows={8} maxLength={50000} value={form.terms} onChange={event => change({ terms: event.target.value })} helperText="Sind welche hinterlegt, muss der Kunde zustimmen. Der Wortlaut wird mit der Bestellung gespeichert." />
        </Card>
        <Card title="Datenschutz">
          <Input label="Abgelehnte und stornierte Bestellungen anonymisieren nach (Tagen)" inputMode="numeric" value={keep} error={retention === null ? 'Bitte 1 bis 3650 angeben.' : undefined} onChange={event => { setKeep(event.target.value); save.reset() }} helperText="Danach werden Name und Kontaktdaten daraus entfernt." />
        </Card>
        {admin && <div className="module-actions">
          <span role="status">{save.isSuccess && 'Gespeichert'}</span>
          {(problem || save.error) && <span className="is-warning" role="alert">{problem || wireError(save.error)}</span>}
          <button type="submit" className="btn btn--primary" disabled={!!problem || save.isPending}>{save.isPending ? 'Wird gespeichert…' : 'Speichern'}</button>
        </div>}
      </fieldset>
    </form>
  )
}

export default function ShopSettingsPage() {
  const { admin } = usePermissions()
  const settings = useQuery({ queryKey: [...shopStaffKey, 'settings'], queryFn: shopStaffApi.settings, staleTime: 0 })
  return <Loaded query={settings} failed="Die Einstellungen konnten nicht geladen werden">{data => <SettingsForm setup={data} admin={admin} />}</Loaded>
}
