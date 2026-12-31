import { NavLink, Outlet } from 'react-router-dom'
import '../../styles/modulePage.scss'

const pages: [string, string, boolean?][] = [
  ['/warehouse', 'Bestand', true], ['/warehouse/places', 'Lagerorte'], ['/warehouse/transfers', 'Transfers'],
  ['/warehouse/bookings', 'Wareneingang & Sperren'], ['/warehouse/cleaning', 'Reinigung'], ['/inventory', 'Inventur'], ['/warehouse/flightcases', 'Flightcases'],
]

/** Gemeinsame Reiterleiste aller Seiten rund um das Lager. */
export default function WarehouseArea() {
  return <>
    <div className="module-ui module-area-nav">
      <nav className="module-tabs" aria-label="Lager-Bereiche">
        {pages.map(([path, label, end]) => <NavLink key={path} to={path} end={end}>{label}</NavLink>)}
      </nav>
    </div>
    <Outlet />
  </>
}
