import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Package } from 'lucide-react'
import { DateTimeInput } from '../../components/Form/DateTimeInput'
import { formatMoney, formatPercent } from '../../services/finance'
import { shopApi, shopFailure, shopPhotoUrl, type DeliveryCost, type DeliveryPlace, type ShopContent, type ShopInfo, type ShopLine, type ShopPrice, type ShopTax, type ShopTotal } from '../../services/shop'
import { periodBounds, useShop, type Bounds, type Moment } from '../../services/shopCart'
import { contents, ON_REQUEST, stockText } from './shopText'

/** Feste Antworten des Servers noch einmal zu holen ändert nichts. */
export const retryShop = (count: number, error: unknown) => { const { status } = shopFailure(error); return count < 1 && (!status || status >= 500) }

/** Ohne Foto steht dort ein Symbol. */
export function ShopPhoto({ id, size = 'thumbnail', alt = '' }: { id: string | null; size?: 'large' | 'thumbnail'; alt?: string }) {
  const [failed, setFailed] = useState('')
  return <span className={`shop-photo shop-photo--${size}`}>{id && failed !== id ? <img src={shopPhotoUrl(id, size)} alt={alt} loading={size === 'large' ? 'eager' : 'lazy'} onError={() => setFailed(id)} /> : <Package aria-hidden />}</span>
}

export function Stock({ available, wanted }: { available: number; wanted: number }) {
  const { text, state } = stockText(available, wanted)
  return <span className={`shop-stock shop-stock--${state}`}>{text}</span>
}

export const Price = ({ price }: { price: ShopPrice | null }) => price ? <strong className="shop-price">{formatMoney(price.gross)}</strong> : <span className="shop-price shop-price--open">{ON_REQUEST}</span>

/** Mietbeginn und Mietende, mit freiwilliger Uhrzeit. Gilt für den ganzen Warenkorb. */
export function PeriodFields({ info }: { info: ShopInfo }) {
  const period = useShop(state => state.period), setPeriod = useShop(state => state.setPeriod)
  const { problem } = periodBounds(period, info)
  const change = (side: 'start' | 'end', value: Partial<Moment>) => {
    const next = { ...period, [side]: { ...period[side], ...value } }
    if (side === 'start' && value.date && (!next.end.date || next.end.date < value.date)) next.end = { date: value.date, time: '' }
    setPeriod(next)
  }
  return (
    <fieldset className="shop-period">
      <legend>Wann möchten Sie mieten?</legend>
      <div className="shop-period__fields">
        <DateTimeInput label="Von" timeLabel="Uhrzeit Mietbeginn" date={period.start.date} time={period.start.time} min={info.earliest_day} onDate={date => change('start', { date })} onTime={time => change('start', { time })} />
        <DateTimeInput label="Bis" timeLabel="Uhrzeit Mietende" date={period.end.date} time={period.end.time} min={period.start.date || info.earliest_day} onDate={date => change('end', { date })} onTime={time => change('end', { time })} />
      </div>
      {problem ? <p className="shop-alert" role="alert">{problem}</p> : <p className="shop-hint">Ohne Uhrzeit gelten ganze Tage, der letzte Tag zählt mit.</p>}
    </fieldset>
  )
}

/** Preis und Verfügbarkeit einer Auswahl; rechnet nur, wenn der Zeitraum feststeht. */
const goodsKey = (bounds: Bounds | null, lines: ShopLine[]) => ['shop', 'quote', bounds?.start, bounds?.end, lines.map(line => `${line.kind}:${line.id}:${line.quantity}`).join(',')]
export const quoteKey = (bounds: Bounds | null, lines: ShopLine[], place: DeliveryPlace | null = null) => [...goodsKey(bounds, lines), place ? `${place.country} ${place.zip} ${place.city}` : '']
export function useShopQuote(bounds: Bounds | null, lines: ShopLine[], place: DeliveryPlace | null = null) {
  return useQuery({
    queryKey: quoteKey(bounds, lines, place), queryFn: () => shopApi.quote(bounds!.start, bounds!.end, lines, place), enabled: !!bounds && lines.length > 0, staleTime: 30_000, retry: retryShop,
    // Ändert sich nur der Lieferort, bleibt die Zusammenfassung stehen, bis der neue Preis da ist.
    placeholderData: (last, query) => query && goodsKey(bounds, lines).every((part, index) => query.queryKey[index] === part) ? last : undefined,
  })
}

export function Included({ items, unit }: { items: ShopContent[]; unit: string }) {
  return items.length ? <small>{`Enthalten je ${unit}:`} {contents(items)}</small> : null
}

/** Summe mit Umsatzsteuer. Fehlt ein Preis, ist es ausdrücklich nur ein Teil. */
export function Totals({ total, complete, tax, delivery = '' }: { total: ShopTotal | null; complete: boolean; tax: ShopTax; delivery?: string }) {
  return (
    <div className="shop-totals">
      {total ? <dl>
        {!tax.kleinunternehmer && <><div><dt>Netto</dt><dd>{formatMoney(total.net)}</dd></div><div><dt>{formatPercent(tax.vat_rate)} Umsatzsteuer</dt><dd>{formatMoney(total.vat)}</dd></div></>}
        <div className="shop-totals__sum"><dt>{complete ? 'Gesamtpreis' : 'Zwischensumme'}</dt><dd>{formatMoney(total.gross)}</dd></div>
      </dl> : <p><strong>{ON_REQUEST}</strong></p>}
      {total && tax.kleinunternehmer && <p className="shop-hint">Gemäß § 19 UStG wird keine Umsatzsteuer berechnet.</p>}
      {total && !complete && <p className="shop-hint">Die Zwischensumme enthält nur Artikel mit festem Preis. Für die übrigen nennen wir Ihnen den Preis vor der Zusage.</p>}
      {!total && <p className="shop-hint">Den Preis nennen wir Ihnen, bevor Sie sich entscheiden.</p>}
      {delivery && <p className="shop-hint">{delivery}</p>}
    </div>
  )
}

export interface SummaryLine { name: string; unit: string; quantity: number; included: ShopContent[]; price: ShopPrice | null; available?: number }

/** Was zur Lieferung offen ist; leer, wenn der Preis feststeht. */
export const openDelivery = (cost: DeliveryCost | null) => cost && !cost.price ? 'Lieferkosten sind nicht enthalten. Wir nennen sie Ihnen vor der Zusage.' : ''

export function Summary({ lines, prices, delivery = null }: { lines: SummaryLine[]; prices: boolean; delivery?: DeliveryCost | null }) {
  return (
    <ul className="shop-summary">
      {lines.map((line, index) => <li key={index}>
        <div><strong>{line.quantity} × {line.name}</strong><Included items={line.included} unit={line.unit} />
          {line.available !== undefined && line.available < line.quantity && <Stock available={line.available} wanted={line.quantity} />}</div>
        {prices && <Price price={line.price} />}
      </li>)}
      {delivery?.price && <li>
        <div><strong>Lieferung</strong>{delivery.km !== null && <small>{delivery.km} km einfache Strecke</small>}</div>
        {delivery.price.gross ? <Price price={delivery.price} /> : <strong className="shop-price">kostenlos</strong>}
      </li>}
    </ul>
  )
}
