import { NavLink, Outlet } from 'react-router-dom'
import '../../styles/modulePage.scss'

const pages = [
  ['/equipment', 'Geräte'], ['/equipment/types', 'Typen'], ['/equipment/bundles', 'Sets'], ['/equipment/prices', 'Preise'], ['/equipment/labels', 'Etiketten'],
  ['/equipment/timeline', 'Zeitleiste'], ['/shortages', 'Engpässe'],
]

/** Gemeinsame Reiterleiste aller Seiten rund um die Geräte. */
export default function EquipmentArea() {
  return <>
    <div className="module-ui module-area-nav">
      <nav className="module-tabs" aria-label="Equipment-Bereiche">
        {pages.map(([path, label]) => <NavLink key={path} to={path} end>{label}</NavLink>)}
      </nav>
    </div>
    <Outlet />
  </>
}
