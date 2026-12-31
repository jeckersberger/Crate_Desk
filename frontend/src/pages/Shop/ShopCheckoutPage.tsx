import { useEffect, useRef, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { Select } from '../../components/Form/Select'
import { TextArea } from '../../components/Form/TextArea'
import { COUNTRIES } from '../../config/countries'
import { parseCart, shopApi, shopError, shopFailure, FULFILMENTS, type DeliveryPlace, type Fulfilment, type ShopContact, type ShopInfo, type ShopOrderBody } from '../../services/shop'
import { newOperation, pendingOrder, periodBounds, useShop } from '../../services/shopCart'
import { periodText } from '../../utils/berlinTime'
import { cartObstacle } from './ShopCartPage'
import { openDelivery, quoteKey, Summary, Totals, useShopQuote } from './ShopParts'
import { contractNote, deliveryNote } from './shopText'

const sendLabel = { request: 'Unverbindlich anfragen', order: 'Zahlungspflichtig bestellen' }

/** Der Ort für den Lieferpreis; leer, solange er unvollständig ist oder es nichts zu berechnen gibt. */
function priceablePlace(info: ShopInfo, contact: ShopContact): DeliveryPlace | null {
  const zip = contact.delivery_zip.trim(), city = contact.delivery_city.trim().replace(/\s+/g, ' ')
  return info.delivery_cost.mode !== 'request' && contact.country === 'DE' && /^\d{5}$/.test(zip) && city.length > 1 ? { zip, city, country: 'DE' } : null
}

export default function ShopCheckoutPage({ info }: { info: ShopInfo }) {
  const navigate = useNavigate(), client = useQueryClient()
  const { lines, period, contact, setContact, ordered } = useShop()
  const { bounds } = periodBounds(period, info)
  const offered = (Object.keys(FULFILMENTS) as Fulfilment[]).filter(way => info[way])
  const fulfilment = offered.includes(contact.fulfilment) ? contact.fulfilment : offered[0]
  const wanted = fulfilment === 'delivery' ? priceablePlace(info, contact) : null, target = wanted ? `${wanted.zip} ${wanted.city}` : ''
  // Erst fragen, wenn der Ort zu Ende getippt ist.
  const [settled, setSettled] = useState(target)
  useEffect(() => { const timer = setTimeout(() => setSettled(target), target ? 600 : 0); return () => clearTimeout(timer) }, [target])
  const place = settled === target ? wanted : null
  const quote = useShopQuote(bounds, lines, place), cart = quote.data, counting = settled !== target || quote.isFetching
  const [accepted, setAccepted] = useState(false), [website, setWebsite] = useState('')
  const [pending, setPending] = useState(pendingOrder.read), [problem, setProblem] = useState('')
  const operation = useRef(newOperation()), alert = useRef<HTMLParagraphElement>(null)
  // Neue Mietbedingungen brauchen eine neue Zustimmung.
  useEffect(() => setAccepted(false), [info.terms_version])
  useEffect(() => { if (problem) alert.current?.focus() }, [problem])

  const send = useMutation({
    mutationFn: async (body: ShopOrderBody) => { pendingOrder.keep(body); return shopApi.order(body) },
    onSuccess: receipt => {
      pendingOrder.drop(); setPending(null); ordered()
      navigate(`/shop/bestellung#${receipt.token}`, { replace: true, state: { fresh: true } })
    },
    onError: (error, body) => {
      const { status, code, details } = shopFailure(error)
      if (!status || status >= 500) { setPending(body); setProblem(''); return }
      // Eine klare Absage: Es ist nichts gespeichert, und die Angaben lassen sich ändern.
      pendingOrder.drop(); setPending(null); operation.current = newOperation()
      const { name, company, email, phone, street, zip, city, country, fulfilment, delivery_street, delivery_zip, delivery_city, remark } = body
      setContact({ name, company, email, phone, street, zip, city, country, fulfilment, delivery_street, delivery_zip, delivery_city, remark })
      try { if (details) client.setQueryData(quoteKey(bounds, lines, place), parseCart(details)) } catch { void quote.refetch() }
      if (code === 'SHOP_CHANGED') void client.invalidateQueries({ queryKey: ['shop'] })
      setProblem(shopError(error))
    },
  })

  if (pending) return (
    <div className="shop-card">
      <h1>{send.isPending ? 'Wird gesendet…' : 'Ist Ihre Nachricht angekommen?'}</h1>
      <p role="alert">Die Verbindung wurde unterbrochen, bevor eine Antwort kam. Bitte senden Sie noch einmal. Kam die erste Nachricht schon an, entsteht dadurch keine zweite.</p>
      <div className="shop-buttons">
        <button type="button" className="btn btn--primary" disabled={send.isPending} onClick={() => send.mutate(pending)}>{send.isPending ? 'Wird gesendet…' : 'Noch einmal senden'}</button>
        <button type="button" className="btn btn--secondary" disabled={send.isPending} onClick={() => { pendingOrder.drop(); setPending(null); operation.current = newOperation() }}>Verwerfen</button>
      </div>
      <p className="shop-hint">Bei Fragen: {[info.company.phone, info.company.email].filter(Boolean).join(', ')}</p>
    </div>
  )
  const obstacle = cartObstacle(info, cart)
  if (!lines.length || !bounds) return <div className="shop-card"><h1>Ihre Angaben</h1><p>{lines.length ? 'Bitte wählen Sie zuerst den Zeitraum.' : 'Ihr Warenkorb ist leer.'}</p><Link to={lines.length ? '/shop/warenkorb' : '/shop'} className="btn btn--primary">{lines.length ? 'Zum Warenkorb' : 'Artikel aussuchen'}</Link></div>

  const field = (key: keyof ShopContact, label: string, extra: Partial<React.InputHTMLAttributes<HTMLInputElement>> = {}) =>
    <Input label={extra.required === false ? `${label} (freiwillig)` : label} required maxLength={200} value={contact[key]} onChange={event => setContact({ [key]: event.target.value })} {...extra} />
  const submit = (event: React.FormEvent) => {
    event.preventDefault()
    if (!cart || counting || obstacle || send.isPending) return
    setProblem('')
    send.mutate({
      ...contact, fulfilment, operation_id: operation.current, mode: info.mode, ...bounds, lines: lines.map(({ kind, id, quantity }) => ({ kind, id, quantity })),
      expected_gross: cart.total?.gross ?? null, terms_version: info.terms_version, terms_accepted: accepted, website,
    })
  }
  return <>
    <Link to="/shop/warenkorb" className="shop-back">← Zum Warenkorb</Link>
    <h1 className="shop-title">{info.mode === 'order' ? 'Bestellen' : 'Anfragen'}</h1>
    <form onSubmit={submit}>
      <fieldset className="shop-card" disabled={send.isPending}>
        <legend className="shop-visually-hidden">Ihre Angaben</legend>
        <h2>Ihre Angaben</h2>
        <div className="shop-fields">
          {field('name', 'Vor- und Nachname', { maxLength: 150, autoComplete: 'name' })}{field('company', 'Firma', { required: false, autoComplete: 'organization' })}
          {field('email', 'E-Mail-Adresse', { type: 'email', maxLength: 255, autoComplete: 'email' })}{field('phone', 'Telefon', { type: 'tel', maxLength: 50, autoComplete: 'tel' })}
          {field('street', 'Straße und Hausnummer', { autoComplete: 'street-address' })}{field('zip', 'Postleitzahl', { maxLength: 20, autoComplete: 'postal-code' })}{field('city', 'Ort', { maxLength: 100, autoComplete: 'address-level2' })}
          <Select label="Land" autoComplete="country" value={contact.country} onChange={event => setContact({ country: event.target.value })} options={COUNTRIES.map(([value, label]) => ({ value, label }))} />
        </div>
        {offered.length > 1 ? <fieldset className="shop-choice"><legend>Abholen oder liefern lassen?</legend>
          {offered.map(way => <label key={way}><input type="radio" name="fulfilment" checked={fulfilment === way} onChange={() => setContact({ fulfilment: way })} /> {way === 'pickup' ? 'Ich hole selbst ab' : 'Bitte liefern'}</label>)}
        </fieldset> : <p>{fulfilment === 'pickup' ? 'Sie holen die Artikel selbst bei uns ab.' : 'Wir liefern die Artikel zu Ihnen.'}</p>}
        {fulfilment === 'delivery' && <div className="shop-fields" role="group" aria-label="Lieferadresse">
          {field('delivery_street', 'Lieferadresse: Straße und Hausnummer')}{field('delivery_zip', 'Lieferadresse: Postleitzahl', { maxLength: 20 })}{field('delivery_city', 'Lieferadresse: Ort', { maxLength: 100 })}
          <button type="button" className="btn btn--secondary" onClick={() => setContact({ delivery_street: contact.street, delivery_zip: contact.zip, delivery_city: contact.city })}>Anschrift von oben übernehmen</button>
        </div>}
        {fulfilment === 'delivery' && <p className="shop-hint">{deliveryNote(info.delivery_cost)}{info.delivery_cost.mode === 'distance' && ' Für die Entfernung gehen Postleitzahl und Ort, aber kein Name und keine Straße, an den Routendienst openrouteservice (HeiGIT, Heidelberg).'}</p>}
        <TextArea label="Bemerkung (freiwillig)" maxLength={2000} rows={3} value={contact.remark} onChange={event => setContact({ remark: event.target.value })} />
        <div className="shop-website" aria-hidden="true"><label>Website bitte leer lassen<input type="text" name="website" tabIndex={-1} autoComplete="off" value={website} onChange={event => setWebsite(event.target.value)} /></label></div>
      </fieldset>
      <section className="shop-card" aria-label="Zusammenfassung">
        <h2>Zusammenfassung</h2>
        <p><strong>Zeitraum:</strong> {periodText(bounds.start, bounds.end, ' bis ')}<br /><strong>{FULFILMENTS[fulfilment]}</strong></p>
        {quote.error ? <div className="shop-alert" role="alert">{shopError(quote.error)} <button type="button" onClick={() => void quote.refetch()}>Erneut versuchen</button></div>
          : !cart ? <p role="status">Preise und Verfügbarkeit werden geprüft…</p>
            : <><Summary lines={cart.lines} prices={info.show_prices} delivery={cart.delivery} /><Totals total={cart.total} complete={cart.complete} tax={info} delivery={fulfilment !== 'delivery' ? '' : counting ? 'Lieferkosten werden berechnet…' : info.delivery_cost.mode !== 'request' && !wanted && contact.country === 'DE' ? 'Lieferkosten stehen fest, sobald Postleitzahl und Ort der Lieferung ausgefüllt sind.' : openDelivery(cart.delivery ?? { price: null, km: null })} /></>}
        {obstacle && <p className="shop-alert">{obstacle} <Link to="/shop/warenkorb">Zum Warenkorb</Link></p>}
        {info.terms && <label className="shop-check"><input type="checkbox" required checked={accepted} onChange={event => setAccepted(event.target.checked)} /><span>Ich habe die <Link to="/shop/mietbedingungen" target="_blank">Mietbedingungen</Link> gelesen und stimme ihnen zu.</span></label>}
        <p className="shop-hint">{info.mode === 'order' ? `${info.company.name} verwendet Ihre Angaben nur, um Ihre Bestellung zu bearbeiten.` : `${info.company.name} verwendet Ihre Angaben nur, um Ihre Anfrage zu bearbeiten.`} Mehr dazu in der <Link to="/datenschutz?shop" target="_blank">Datenschutzerklärung</Link>.</p>
        <p>{contractNote(info)}</p>
        {problem && <p ref={alert} tabIndex={-1} className="shop-alert" role="alert">{problem}</p>}
        <button type="submit" className="btn btn--primary shop-main-button" disabled={!cart || counting || !!quote.error || !!obstacle || send.isPending}>{send.isPending ? 'Wird gesendet…' : sendLabel[info.mode]}</button>
      </section>
    </form>
  </>
}
