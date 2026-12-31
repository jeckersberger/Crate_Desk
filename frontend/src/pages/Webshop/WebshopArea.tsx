import { NavLink, Outlet } from 'react-router-dom'
import '../../styles/modulePage.scss'
import '../Invoices/Finance.scss'
import './Webshop.scss'

/** Rahmen der internen Webshop-Seiten. */
export default function WebshopArea() {
  return (
    <div className="module-ui finance-ui webshop-ui">
      <header className="module-head">
        <div><h1 className="page-title">Webshop</h1><p className="module-hint">Kunden suchen online aus und schicken eine Bestellung. Erst wenn Sie zusagen, wird etwas reserviert.</p></div>
        <a className="btn btn--secondary" href="/shop" target="_blank" rel="noreferrer">Shop ansehen</a>
      </header>
      <nav className="module-tabs" aria-label="Webshop"><NavLink to="/webshop" end>Bestellungen</NavLink><NavLink to="/webshop/angebot">Was steht im Shop</NavLink><NavLink to="/webshop/einstellungen">Einstellungen</NavLink></nav>
      <Outlet />
    </div>
  )
}
