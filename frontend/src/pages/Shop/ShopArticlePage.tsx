import { useEffect, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link, useParams } from 'react-router-dom'
import { Input } from '../../components/Form/Input'
import { formatMoney } from '../../services/finance'
import { shopApi, shopError, shopFailure, SHOP_KINDS, type ShopArticle, type ShopInfo, type ShopKind } from '../../services/shop'
import { MAX_LINES, MAX_QUANTITY, periodBounds, useShop } from '../../services/shopCart'
import { OwnText } from '../Legal/LegalPage'
import { PeriodFields, Price, retryShop, ShopPhoto, Stock, useShopQuote } from './ShopParts'
import { contents, daysText, taxNote } from './shopText'

function Photos({ article }: { article: ShopArticle }) {
  const [index, setIndex] = useState(0)
  const { photo_ids: ids, name } = article
  return (
    <div className="shop-photos">
      <ShopPhoto id={ids[index] ?? null} size="large" alt={ids.length > 1 ? `${name}, Foto ${index + 1} von ${ids.length}` : name} />
      {ids.length > 1 && <div role="group" aria-label="Weitere Fotos">{ids.map((id, at) => <button key={id} type="button" aria-label={`Foto ${at + 1} zeigen`} aria-pressed={at === index} onClick={() => setIndex(at)}><ShopPhoto id={id} /></button>)}</div>}
    </div>
  )
}

/** Mengen gibt es nur als ganze Zahlen; ungültige Eingaben bleiben stehen, bis sie stimmen. */
export const parseCount = (text: string) => /^\d{1,4}$/.test(text.trim()) && Number(text) >= 1 && Number(text) <= MAX_QUANTITY ? Number(text) : null

function Order({ article, info }: { article: ShopArticle; info: ShopInfo }) {
  const period = useShop(state => state.period), add = useShop(state => state.add)
  const { bounds, problem } = periodBounds(period, info)
  const [text, setText] = useState('1'), [chosen, setChosen] = useState<string[]>([]), [added, setAdded] = useState(''), [settled, setSettled] = useState(1)
  const quantity = parseCount(text)
  // Beim Tippen nicht jede Ziffer einzeln anfragen.
  useEffect(() => { if (quantity === null) return; const timer = setTimeout(() => setSettled(quantity), 300); return () => clearTimeout(timer) }, [quantity])
  const picks = article.suggestions.filter(item => chosen.includes(item.id))
  const linesFor = (count: number) => [{ kind: article.kind, id: article.id, quantity: count, name: article.name }, ...picks.map(item => ({ kind: item.kind, id: item.id, quantity: Math.min(item.quantity * count, MAX_QUANTITY), name: item.name }))]
  const quote = useShopQuote(bounds, linesFor(settled)), lines = quote.data?.lines
  const current = settled === quantity ? lines : undefined
  const put = () => {
    if (quantity === null) return
    setAdded(add(linesFor(quantity)) ? 'ok' : 'full')
  }
  return (
    <div className="shop-card shop-order">
      <PeriodFields info={info} />
      <Input label="Menge" type="number" inputMode="numeric" min={1} max={MAX_QUANTITY} value={text} onChange={event => { setText(event.target.value); setAdded('') }} error={quantity === null ? 'Bitte eine Menge von 1 bis 1.000 angeben.' : undefined} />
      {article.suggestions.length > 0 && <fieldset className="shop-suggestions">
        <legend>Passt dazu</legend>
        {article.suggestions.map(item => {
          const line = lines?.find(entry => entry.id === item.id && entry.kind === item.kind)
          return <label key={item.id}>
            <input type="checkbox" checked={chosen.includes(item.id)} onChange={event => { setAdded(''); setChosen(event.target.checked ? [...chosen, item.id] : chosen.filter(id => id !== item.id)) }} />
            <ShopPhoto id={item.photo_id} />
            <span><strong>{item.quantity * settled} × {item.name}</strong>{item.description && <small>{item.description}</small>}{line && <small>{line.price && <>{formatMoney(line.price.gross)} · </>}<Stock available={line.available} wanted={line.quantity} /></small>}</span>
          </label>
        })}
      </fieldset>}
      <div className="shop-offer" role="status" aria-busy={quote.isFetching}>
        {!bounds ? <span className="shop-hint">{problem ? 'Bitte zuerst den Zeitraum anpassen.' : 'Preis und Verfügbarkeit sehen Sie, sobald der Zeitraum gewählt ist.'}</span>
          : quote.error ? <span>{shopError(quote.error)}</span>
            : !quote.data || !current?.[0] ? <span>Wird berechnet…</span>
              : <><div><Price price={info.show_prices ? current[0].price : null} />{current[0].price && <small> für {quantity} {current[0].unit}, {daysText(quote.data.days)}</small>}</div><Stock available={current[0].available} wanted={current[0].quantity} /></>}
      </div>
      <button type="button" className="btn btn--primary shop-main-button" disabled={quantity === null} onClick={put}>In den Warenkorb</button>
      <div role="status">
        {added === 'ok' && <p className="shop-done">Liegt im Warenkorb. <Link to="/shop/warenkorb">Zum Warenkorb</Link> oder <Link to="/shop">weiter aussuchen</Link></p>}
        {added === 'full' && <p className="shop-alert">Der Warenkorb ist voll: Es sind höchstens {MAX_LINES} verschiedene Artikel möglich.</p>}
      </div>
      {info.show_prices && <p className="shop-hint">{taxNote(info)}</p>}
    </div>
  )
}

export default function ShopArticlePage({ info }: { info: ShopInfo }) {
  const { kind = '', id = '' } = useParams(), known = kind in SHOP_KINDS
  const ref = { kind: kind as ShopKind, id }
  const { data: article, error, isPending, refetch } = useQuery({ queryKey: ['shop', 'article', kind, id], queryFn: () => shopApi.article(ref), enabled: known, staleTime: 60_000, retry: retryShop })
  const back = <Link to="/shop" className="shop-back">← Alle Artikel</Link>
  if (!known || shopFailure(error).status === 404) return <>{back}<div className="shop-card"><h1>Artikel nicht gefunden</h1><p>Diesen Artikel gibt es im Shop nicht (mehr).</p></div></>
  if (!article) return isPending ? <>{back}<p role="status">Artikel wird geladen…</p></> : <>{back}<div className="shop-alert" role="alert">{shopError(error)} <button type="button" onClick={() => void refetch()}>Erneut versuchen</button></div></>
  return <>
    {back}
    <div className="shop-article" key={article.id}>
      <div>
        <Photos article={article} />
        <h1 className="shop-title">{article.name}</h1>
        {article.description && <OwnText text={article.description} />}
        {article.included.length > 0 && <p><strong>Gehört immer dazu:</strong> {contents(article.included)}</p>}
      </div>
      <Order article={article} info={info} />
    </div>
  </>
}
