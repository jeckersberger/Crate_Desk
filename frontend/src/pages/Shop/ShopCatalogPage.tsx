import { useEffect, useState } from 'react'
import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { Link } from 'react-router-dom'
import { useAddressFilters } from '../../hooks/useAddressFilters'
import { Input } from '../../components/Form/Input'
import { counted } from '../../services/finance'
import { shopApi, shopError, SHOP_PAGE_SIZE, type ShopCard, type ShopCategory, type ShopInfo } from '../../services/shop'
import { periodBounds, useShop } from '../../services/shopCart'
import { OwnText } from '../Legal/LegalPage'
import { PeriodFields, Price, retryShop, ShopPhoto, Stock } from './ShopParts'
import { taxNote } from './shopText'

function Categories({ all, chosen, choose }: { all: ShopCategory[]; chosen: string; choose: (id: string) => void }) {
  const known = new Map(all.map(item => [item.id, item]))
  const parent = (item: ShopCategory) => item.parent_id && known.has(item.parent_id) ? item.parent_id : ''
  // Vom gewählten Eintrag nach oben: Jede Ebene zeigt eine Zeile.
  const path: string[] = []
  for (let id = chosen; known.has(id) && !path.includes(id); id = parent(known.get(id)!)) path.unshift(id)
  return <>{['', ...path].map((level, depth) => {
    const items = all.filter(item => parent(item) === level)
    if (!items.length) return null
    return (
      <div key={level} className="shop-chips" role="group" aria-label={depth ? `Unterkategorien von ${known.get(level)?.name}` : 'Kategorien'}>
        {!depth && <button type="button" aria-pressed={!chosen} onClick={() => choose('')}>Alles</button>}
        {items.map(item => <button key={item.id} type="button" aria-pressed={path.includes(item.id)} onClick={() => choose(item.id)}>{item.name}</button>)}
      </div>
    )
  })}</>
}

function Card({ item, dated, prices }: { item: ShopCard; dated: boolean; prices: boolean }) {
  return (
    <li><Link to={`/shop/artikel/${item.kind}/${item.id}`} className="shop-item">
      <ShopPhoto id={item.photo_id} />
      <div className="shop-item__text">
        <h2>{item.name}</h2>
        {item.description && <p>{item.description}</p>}
        <div className="shop-item__foot">
          {dated ? <><Price price={prices ? item.price : null} />{item.available !== null && <Stock available={item.available ? 1 : 0} wanted={1} />}</> : <span className="shop-hint">{prices ? 'Preis nach Wahl des Zeitraums' : 'Preis auf Anfrage'}</span>}
        </div>
      </div>
    </Link></li>
  )
}

export default function ShopCatalogPage({ info }: { info: ShopInfo }) {
  const [params, change] = useAddressFilters('seite')
  const period = useShop(state => state.period), { bounds, problem } = periodBounds(period, info)
  const search = (params.get('suche') ?? '').slice(0, 100), category = params.get('kategorie') ?? '', page = Math.max(Number(params.get('seite')) || 1, 1)
  const [text, setText] = useState(search)
  const go = (values: Record<string, string>, replace = false) => change(values, replace)
  useEffect(() => setText(search), [search])
  useEffect(() => {
    if (text.trim() === search) return
    const timer = setTimeout(() => go({ suche: text.trim() }, true), 350)
    return () => clearTimeout(timer)
  // eslint-disable-next-line react-hooks/exhaustive-deps -- go gehört zu params: Eine inzwischen gewählte Kategorie bleibt erhalten
  }, [text, params])
  const categories = useQuery({ queryKey: ['shop', 'categories'], queryFn: shopApi.categories, staleTime: 5 * 60_000, retry: retryShop })
  const query = { search, category, page, start: bounds?.start ?? '', end: bounds?.end ?? '' }
  const items = useQuery({ queryKey: ['shop', 'items', query], queryFn: ({ signal }) => shopApi.items(query, signal), staleTime: 60_000, retry: retryShop, placeholderData: keepPreviousData })
  const pages = Math.ceil((items.data?.total ?? 0) / SHOP_PAGE_SIZE)
  return <>
    <h1 className="shop-title">Mieten bei {info.company.name}</h1>
    {info.greeting && <div className="shop-greeting"><OwnText text={info.greeting} /></div>}
    <section className="shop-card" aria-label="Zeitraum und Suche">
      <PeriodFields info={info} />
      <Input label="Suche" type="search" maxLength={100} placeholder="z. B. Scheinwerfer" value={text} onChange={event => setText(event.target.value)} />
      {!!categories.data?.length && <Categories all={categories.data} chosen={category} choose={id => go({ kategorie: id })} />}
    </section>
    {!bounds && !problem && <p className="shop-notice" role="status">Wählen Sie zuerst einen Zeitraum. Dann sehen Sie, was frei ist{info.show_prices ? ' und was es kostet' : ''}.</p>}
    {items.error && !items.isFetching ? <div className="shop-alert" role="alert">{shopError(items.error)} <button type="button" onClick={() => void items.refetch()}>Erneut versuchen</button></div>
      : !items.data ? <p role="status">Artikel werden geladen…</p>
        : <section aria-label="Artikel" aria-busy={items.isFetching}>
          <p className="shop-hint" role="status">{counted(items.data.total, 'Artikel', 'Artikel')}{info.show_prices && bounds && <> · Preise für je ein Stück im gewählten Zeitraum. {taxNote(info)}</>}</p>
          {items.data.rows.length ? <ul className={`shop-grid ${items.isPlaceholderData ? 'shop-grid--old' : ''}`}>{items.data.rows.map(item => <Card key={`${item.kind}:${item.id}`} item={item} dated={!!bounds} prices={info.show_prices} />)}</ul>
            : <p className="shop-card">{search || category ? 'Dazu haben wir nichts gefunden. Versuchen Sie einen anderen Suchbegriff oder eine andere Kategorie.' : 'Hier gibt es noch keine Artikel.'}</p>}
          {pages > 1 && <nav className="shop-pages" aria-label="Seiten">
            <button type="button" className="btn btn--secondary" disabled={page <= 1} onClick={() => { go({ seite: String(page - 1) }); window.scrollTo(0, 0) }}>Zurück</button>
            <span>Seite {page} von {pages}</span>
            <button type="button" className="btn btn--secondary" disabled={page >= pages} onClick={() => { go({ seite: String(page + 1) }); window.scrollTo(0, 0) }}>Weiter</button>
          </nav>}
        </section>}
  </>
}
