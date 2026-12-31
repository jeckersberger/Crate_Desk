import { useEffect } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Moon, ShoppingCart, Store, Sun } from 'lucide-react'
import { Link, Route, Routes, useLocation } from 'react-router-dom'
import LanguageLinks from '../../components/LanguageLinks/LanguageLinks'
import { LoginLogo } from '../../components/CompanyLogo/CompanyLogo'
import { counted } from '../../services/finance'
import { shopApi, shopError, shopFailure, type ShopInfo } from '../../services/shop'
import { useShop } from '../../services/shopCart'
import { useThemeStore } from '../../stores/themeStore'
import { OwnText } from '../Legal/LegalPage'
import { retryShop } from './ShopParts'
import ShopArticlePage from './ShopArticlePage'
import ShopCartPage from './ShopCartPage'
import ShopCatalogPage from './ShopCatalogPage'
import ShopCheckoutPage from './ShopCheckoutPage'
import ShopStatusPage from './ShopStatusPage'
import './Shop.scss'

function Header({ info }: { info: ShopInfo }) {
  const pieces = useShop(state => state.lines.reduce((sum, line) => sum + line.quantity, 0))
  const dark = useThemeStore(state => state.isDarkMode), toggle = useThemeStore(state => state.toggleDarkMode)
  return (
    <header className="shop-header">
      <a className="shop-skip" href="#shop-inhalt" onClick={event => { event.preventDefault(); document.getElementById('shop-inhalt')?.focus() }}>Zum Inhalt springen</a>
      <Link to="/shop" className="shop-brand"><LoginLogo><Store aria-hidden /></LoginLogo><span>{info.company.name}</span></Link>
      <nav aria-label="Shop">
        <button type="button" className="shop-icon" onClick={toggle} aria-label={dark ? 'Helle Darstellung' : 'Dunkle Darstellung'} title={dark ? 'Helle Darstellung' : 'Dunkle Darstellung'}>{dark ? <Sun aria-hidden /> : <Moon aria-hidden />}</button>
        <Link to="/shop/warenkorb" className="btn btn--secondary" aria-label={`Warenkorb, ${counted(pieces, 'Stück', 'Stück')}`}><ShoppingCart size={18} aria-hidden /> <span className="shop-cart-word">Warenkorb</span> <b>{pieces}</b></Link>
      </nav>
    </header>
  )
}

function Terms({ info }: { info: ShopInfo }) {
  return <article className="shop-card shop-text"><h1>Mietbedingungen</h1>{info.terms ? <OwnText text={info.terms} /> : <p>Es sind keine besonderen Mietbedingungen hinterlegt.</p>}</article>
}

export default function ShopApp() {
  const { pathname } = useLocation()
  const { data: info, error, isPending, refetch } = useQuery({ queryKey: ['shop', 'info'], queryFn: shopApi.info, staleTime: 60_000, retry: retryShop })
  useEffect(() => { window.scrollTo(0, 0) }, [pathname])
  useEffect(() => {
    if (!info) return
    const before = document.title
    document.title = `Mieten bei ${info.company.name}`
    return () => { document.title = before }
  }, [info])

  if (isPending) return <div className="shop shop--message"><p role="status">Der Shop wird geladen…</p></div>
  if (!info || shopFailure(error).status === 404) return (
    <div className="shop shop--message">
      {shopFailure(error).status === 404 ? <><h1>Seite nicht gefunden</h1><p>Unter dieser Adresse gibt es nichts zu sehen.</p></>
        : <><h1>Das hat nicht geklappt</h1><p role="alert">{shopError(error)}</p><button type="button" className="btn btn--primary" onClick={() => void refetch()}>Erneut versuchen</button></>}
    </div>
  )
  return (
    <div className="shop">
      <Header info={info} />
      <main id="shop-inhalt" tabIndex={-1}>
        <Routes>
          <Route index element={<ShopCatalogPage info={info} />} />
          <Route path="artikel/:kind/:id" element={<ShopArticlePage info={info} />} />
          <Route path="warenkorb" element={<ShopCartPage info={info} />} />
          <Route path="kasse" element={<ShopCheckoutPage info={info} />} />
          <Route path="bestellung" element={<ShopStatusPage info={info} />} />
          <Route path="mietbedingungen" element={<Terms info={info} />} />
          <Route path="*" element={<div className="shop-card"><h1>Seite nicht gefunden</h1><p><Link to="/shop">Zu allen Artikeln</Link></p></div>} />
        </Routes>
      </main>
      <footer className="shop-footer">
        <address>{[info.company.name, info.company.street, `${info.company.zip} ${info.company.city}`].join(' · ')}{info.company.phone && <> · Telefon {info.company.phone}</>} · <a href={`mailto:${info.company.email}`}>{info.company.email}</a></address>
        <nav aria-label="Rechtliches"><Link to="/impressum?shop">Impressum</Link><Link to="/datenschutz?shop">Datenschutz</Link>{info.terms && <Link to="/shop/mietbedingungen">Mietbedingungen</Link>}<LanguageLinks /></nav>
      </footer>
    </div>
  )
}
