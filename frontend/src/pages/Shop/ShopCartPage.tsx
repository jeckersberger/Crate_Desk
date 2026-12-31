import { useEffect, useState } from 'react'
import { Minus, Plus, Trash2 } from 'lucide-react'
import { Link, useNavigate } from 'react-router-dom'
import { shopError, type ShopCartLine, type ShopInfo } from '../../services/shop'
import { MAX_QUANTITY, periodBounds, useShop, type CartLine } from '../../services/shopCart'
import { Included, PeriodFields, Price, Stock, Totals, useShopQuote } from './ShopParts'
import { parseCount } from './ShopArticlePage'
import { daysText, deliveryNote, taxNote } from './shopText'

function Quantity({ line, name }: { line: CartLine; name: string }) {
  const change = useShop(state => state.setQuantity)
  const [text, setText] = useState(String(line.quantity)), wanted = parseCount(text)
  useEffect(() => setText(String(line.quantity)), [line.quantity])
  useEffect(() => {
    if (wanted === null || wanted === line.quantity) return
    const timer = setTimeout(() => change(line, wanted), 400)
    return () => clearTimeout(timer)
  // eslint-disable-next-line react-hooks/exhaustive-deps -- nur Tippen ändert die Menge
  }, [wanted])
  return (
    <div className="shop-quantity" role="group" aria-label={`Menge ${name}`}>
      <button type="button" className="shop-icon" aria-label={`Weniger ${name}`} disabled={line.quantity <= 1} onClick={() => change(line, line.quantity - 1)}><Minus aria-hidden /></button>
      <input type="number" inputMode="numeric" className="form-input" min={1} max={MAX_QUANTITY} aria-label={`Menge von ${name}`} aria-invalid={wanted === null} value={text} onChange={event => setText(event.target.value)} onBlur={() => { if (wanted === null) setText(String(line.quantity)); else change(line, wanted) }} />
      <button type="button" className="shop-icon" aria-label={`Mehr ${name}`} disabled={line.quantity >= MAX_QUANTITY} onClick={() => change(line, line.quantity + 1)}><Plus aria-hidden /></button>
    </div>
  )
}

function Row({ line, quoted, prices }: { line: CartLine; quoted?: ShopCartLine; prices: boolean }) {
  const remove = useShop(state => state.remove), gone = quoted?.found === false
  const name = quoted?.found ? quoted.name : line.name
  return (
    <li>
      <div>
        {gone ? <strong>{name}</strong> : <Link to={`/shop/artikel/${line.kind}/${line.id}`}><strong>{name}</strong></Link>}
        {gone ? <span className="shop-stock shop-stock--none">gibt es nicht mehr, bitte entfernen</span> : quoted && <><Included items={quoted.included} unit={quoted.unit} /><Stock available={quoted.available} wanted={quoted.quantity} /></>}
      </div>
      <Quantity line={line} name={name} />
      <div className="shop-cart__price">{quoted && !gone && <Price price={prices ? quoted.price : null} />}</div>
      <button type="button" className="shop-icon" aria-label={`${name} entfernen`} onClick={() => remove(line)}><Trash2 aria-hidden /></button>
    </li>
  )
}

/** Warum es noch nicht weitergeht; leer, wenn alles passt. */
export function cartObstacle(info: ShopInfo, quote: ReturnType<typeof useShopQuote>['data']): string {
  if (!quote) return ''
  if (quote.lines.some(line => !line.found)) return 'Mindestens einen Artikel gibt es nicht mehr. Bitte entfernen Sie ihn.'
  if (!quote.available) return 'Nicht alles ist im gewählten Zeitraum frei. Bitte passen Sie Menge oder Zeitraum an.'
  if (info.mode === 'order' && !quote.complete) return `Für mindestens einen Artikel gibt es keinen festen Preis, deshalb lässt er sich hier nicht bestellen. Bitte entfernen Sie ihn oder fragen Sie direkt bei uns: ${[info.company.phone, info.company.email].filter(Boolean).join(', ')}`
  return ''
}

export default function ShopCartPage({ info }: { info: ShopInfo }) {
  const navigate = useNavigate()
  const lines = useShop(state => state.lines), period = useShop(state => state.period), { bounds, problem } = periodBounds(period, info)
  const quote = useShopQuote(bounds, lines), obstacle = cartObstacle(info, quote.data)
  if (!lines.length) return <div className="shop-card"><h1>Warenkorb</h1><p>Ihr Warenkorb ist leer.</p><Link to="/shop" className="btn btn--primary">Artikel aussuchen</Link></div>
  return <>
    <Link to="/shop" className="shop-back">← Weiter aussuchen</Link>
    <h1 className="shop-title">Warenkorb</h1>
    <div className="shop-card"><PeriodFields info={info} /></div>
    <div className="shop-card">
      <ul className="shop-cart">{lines.map(line => <Row key={`${line.kind}:${line.id}`} line={line} quoted={quote.data?.lines.find(item => item.id === line.id && item.kind === line.kind)} prices={info.show_prices} />)}</ul>
      <div aria-live="polite" aria-busy={quote.isFetching}>
        {!bounds ? <p className="shop-notice">{problem ? 'Bitte passen Sie den Zeitraum an.' : 'Bitte wählen Sie noch den Zeitraum.'}</p>
          : quote.error ? <div className="shop-alert" role="alert">{shopError(quote.error)} <button type="button" onClick={() => void quote.refetch()}>Erneut versuchen</button></div>
            : !quote.data ? <p>Preise und Verfügbarkeit werden geprüft…</p>
              : <><p className="shop-hint">Mietdauer: {daysText(quote.data.days)}{info.show_prices && <>. {taxNote(info)}</>}</p><Totals total={quote.data.total} complete={quote.data.complete} tax={info} delivery={info.delivery && info.delivery_cost.mode !== 'request' ? deliveryNote(info.delivery_cost) : ''} /></>}
        {obstacle && <p className="shop-alert">{obstacle}</p>}
      </div>
      <button type="button" className="btn btn--primary shop-main-button" disabled={!quote.data || !!obstacle || !!quote.error} onClick={() => navigate('/shop/kasse')}>Weiter zu Ihren Angaben</button>
      <p className="shop-hint">Im Warenkorb ist noch nichts reserviert.</p>
    </div>
  </>
}
