import { useQuery } from '@tanstack/react-query'
import { Trash2 } from 'lucide-react'
import { Link } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { moneyInput, parseMoney } from '../../services/finance'
import { routeApi } from '../../services/route'
import { DELIVERY_MODES, type DeliveryMode } from '../../services/shop'
import type { DeliveryPricing } from '../../services/shopStaff'

/** Die Eingaben als Text, damit halb Getipptes stehen bleibt. */
export interface PricingForm { mode: DeliveryMode; flat: string; base: string; perKm: string; maxKm: string; freeFrom: string; zones: { prefixes: string; net: string }[] }

export const pricingForm = (saved: DeliveryPricing): PricingForm => ({
  mode: saved.mode, flat: moneyInput(saved.flat_net), base: moneyInput(saved.base_net), perKm: moneyInput(saved.per_km_net), maxKm: saved.max_km ? String(saved.max_km) : '',
  freeFrom: saved.free_from_net ? moneyInput(saved.free_from_net) : '', zones: saved.zones.map(zone => ({ prefixes: zone.prefixes.join(', '), net: moneyInput(zone.net) })),
})

const amount = (text: string) => { const cents = parseMoney(text); return cents !== null && cents >= 0 && cents <= 10_000_000 ? cents : null }
const prefixes = (text: string) => text.split(/[\s,;]+/).filter(Boolean)
const kilometres = (text: string) => /^\d{1,4}$/.test(text.trim()) && Number(text) >= 1 && Number(text) <= 2000 ? Number(text) : null
const badPrefixes = (text: string) => !prefixes(text).length || prefixes(text).some(prefix => !/^\d{1,5}$/.test(prefix))

/** Die fertigen Werte oder der Grund, warum sie noch nicht passen. */
export function readPricing(form: PricingForm, saved: DeliveryPricing): { value: DeliveryPricing; problem: string } {
  const value = { ...saved, mode: form.mode }, wrong = (problem: string) => ({ value, problem })
  const check = 'Bitte die rot markierten Angaben zur Lieferung prüfen.'
  if (form.mode === 'request') return { value, problem: '' }
  const free = form.freeFrom.trim() ? amount(form.freeFrom) : 0
  if (free === null) return wrong(check)
  value.free_from_net = free
  if (form.mode === 'flat') {
    const flat = amount(form.flat)
    if (flat === null) return wrong(check)
    value.flat_net = flat
  } else if (form.mode === 'distance') {
    const base = amount(form.base), perKm = amount(form.perKm), maxKm = kilometres(form.maxKm)
    if (base === null || perKm === null || maxKm === null) return wrong(check)
    if (!base && !perKm) return wrong('Bitte einen Grundpreis oder einen Preis je Kilometer angeben.')
    Object.assign(value, { base_net: base, per_km_net: perKm, max_km: maxKm })
  } else {
    if (!form.zones.length) return wrong('Bitte mindestens ein Liefergebiet anlegen.')
    if (form.zones.some(zone => badPrefixes(zone.prefixes) || amount(zone.net) === null)) return wrong(check)
    const all = form.zones.flatMap(zone => prefixes(zone.prefixes)), twice = all.find((prefix, index) => all.indexOf(prefix) !== index)
    if (twice) return wrong(`Die Postleitzahl ${twice} steht mehrmals da.`)
    value.zones = form.zones.map(zone => ({ prefixes: prefixes(zone.prefixes), net: amount(zone.net)! }))
  }
  return { value, problem: '' }
}

const HINTS: Record<DeliveryMode, string> = {
  request: 'Der Shop weist darauf hin, dass Sie die Kosten vor der Zusage nennen.',
  flat: 'Ein Preis für jede Lieferung in Deutschland.',
  zones: 'Je Gebiet ein Preis. Andere Postleitzahlen bleiben auf Anfrage.',
  distance: 'Grundpreis und Preis je Kilometer ab Ihrer Firmenadresse.',
}
const badAmount = 'Bitte einen Betrag wie 25,00 angeben.'

function RouteState() {
  const route = useQuery({ queryKey: ['transport', 'route-settings'], queryFn: routeApi.settings, staleTime: 0, retry: false })
  return <>
    {route.data?.configured === false && <p className="module-alert">Dafür muss die Routenplanung eingerichtet sein. Bis dahin steht im Shop „auf Anfrage“. <Link to="/settings/route-planning">Zur Routenplanung</Link></p>}
    <p className="module-hint">Gerechnet wird die einfache Strecke, aufgerundet auf ganze Kilometer. An den Routendienst gehen Ihre Firmenadresse sowie Postleitzahl und Ort des Kunden, kein Name und keine Straße.</p>
  </>
}

/** Legt fest, was eine Lieferung im Shop kostet. */
export function DeliveryPricingFields({ form, onChange }: { form: PricingForm; onChange: (form: PricingForm) => void }) {
  const set = (values: Partial<PricingForm>) => onChange({ ...form, ...values })
  const setZone = (at: number, values: Partial<PricingForm['zones'][number]>) => set({ zones: form.zones.map((zone, index) => index === at ? { ...zone, ...values } : zone) })
  const money = (key: 'flat' | 'base' | 'perKm', label: string) => <Input label={label} inputMode="decimal" value={form[key]} error={amount(form[key]) === null ? badAmount : undefined} onChange={event => set({ [key]: event.target.value })} />
  return (
    <div className="webshop-delivery">
      <div className="webshop-choice" role="radiogroup" aria-label="Lieferkosten">
        <strong>Lieferkosten</strong>
        {(Object.keys(DELIVERY_MODES) as DeliveryMode[]).map(mode => <label key={mode}><input type="radio" name="delivery-mode" checked={form.mode === mode} onChange={() => set({ mode, ...(mode === 'zones' && !form.zones.length ? { zones: [{ prefixes: '', net: '' }] } : {}) })} /><span>{DELIVERY_MODES[mode]}<small>{HINTS[mode]}</small></span></label>)}
      </div>
      {form.mode === 'flat' && <div className="module-grid">{money('flat', 'Preis je Lieferung netto (€)')}</div>}
      {form.mode === 'zones' && <>
        <ul className="webshop-zones">{form.zones.map((zone, index) => <li key={index} role="group" aria-label={`Liefergebiet ${index + 1}`}>
          <Input label="Postleitzahlen" inputMode="text" placeholder="90, 91, 922" value={zone.prefixes} error={zone.prefixes && badPrefixes(zone.prefixes) ? 'Nur Ziffern, mit Komma getrennt.' : undefined} onChange={event => setZone(index, { prefixes: event.target.value })} />
          <Input label="Preis netto (€)" inputMode="decimal" value={zone.net} error={zone.net && amount(zone.net) === null ? badAmount : undefined} onChange={event => setZone(index, { net: event.target.value })} />
          <button type="button" className="btn btn--secondary btn--sm" aria-label={`Liefergebiet ${index + 1} entfernen`} onClick={() => set({ zones: form.zones.filter((_, at) => at !== index) })}><Trash2 aria-hidden size={16} /></button>
        </li>)}</ul>
        <div><button type="button" className="btn btn--secondary btn--sm" disabled={form.zones.length >= 50} onClick={() => set({ zones: [...form.zones, { prefixes: '', net: '' }] })}>Gebiet hinzufügen</button></div>
        <p className="module-hint">Der Anfang genügt: 90 gilt für alle Postleitzahlen von 90000 bis 90999. Passen mehrere Gebiete, gilt die genauere Angabe.</p>
      </>}
      {form.mode === 'distance' && <>
        <div className="module-grid">{money('base', 'Grundpreis netto (€)')}{money('perKm', 'Preis je Kilometer netto (€)')}
          <Input label="Höchstens so weit (km)" inputMode="numeric" value={form.maxKm} error={kilometres(form.maxKm) === null ? 'Bitte 1 bis 2000 angeben.' : undefined} onChange={event => set({ maxKm: event.target.value })} helperText="Weiter weg bleibt es auf Anfrage." /></div>
        <RouteState />
      </>}
      {form.mode !== 'request' && <>
        <div className="module-grid"><Input label="Kostenlos ab Warenwert netto (€, freiwillig)" inputMode="decimal" value={form.freeFrom} error={form.freeFrom.trim() && amount(form.freeFrom) === null ? badAmount : undefined} onChange={event => set({ freeFrom: event.target.value })} helperText="Gilt nur dort, wo der Shop einen Lieferpreis kennt." /></div>
        <p className="module-hint">Der Kunde sieht den Endpreis. Lieferungen ins Ausland bleiben auf Anfrage. Die Kosten stehen als eigene Position im Angebot.</p>
      </>}
    </div>
  )
}
